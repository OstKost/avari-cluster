use std::collections::HashMap;
use std::sync::Mutex;

use ed25519_dalek::SigningKey;
use rand_core::{OsRng, RngCore};
use sha2::{Digest, Sha256};

use crate::Error;

pub const INITIATOR_ACCOUNT: &str = "desktop-admin-initiator-ed25519";

/// Narrow storage boundary. The OS keychain is the only production
/// implementation; MemoryStore exists for tests and the vector fixture.
pub trait SecureStore {
    fn get(&self, account: &str) -> Result<Option<Vec<u8>>, Error>;
    fn set(&self, account: &str, secret: &[u8]) -> Result<(), Error>;
    fn delete(&self, account: &str) -> Result<(), Error>;
}

#[derive(Default)]
pub struct MemoryStore {
    values: Mutex<HashMap<String, Vec<u8>>>,
}

impl SecureStore for MemoryStore {
    fn get(&self, account: &str) -> Result<Option<Vec<u8>>, Error> {
        let guard = self
            .values
            .lock()
            .map_err(|_| Error::Store("memory store poisoned".into()))?;
        Ok(guard.get(account).cloned())
    }

    fn set(&self, account: &str, secret: &[u8]) -> Result<(), Error> {
        let mut guard = self
            .values
            .lock()
            .map_err(|_| Error::Store("memory store poisoned".into()))?;
        guard.insert(account.to_string(), secret.to_vec());
        Ok(())
    }

    fn delete(&self, account: &str) -> Result<(), Error> {
        let mut guard = self
            .values
            .lock()
            .map_err(|_| Error::Store("memory store poisoned".into()))?;
        guard.remove(account);
        Ok(())
    }
}

/// SHA-256 fingerprint of the public initiator key without exposing the key.
pub fn key_fingerprint(signing_key: &SigningKey) -> String {
    let digest = Sha256::digest(signing_key.verifying_key().to_bytes());
    digest.iter().map(|byte| format!("{byte:02x}")).collect()
}

/// Read-only fingerprint lookup used before the key is first created.
pub fn stored_key_fingerprint(store: &dyn SecureStore) -> Result<Option<String>, Error> {
    match store.get(INITIATOR_ACCOUNT)? {
        Some(raw) => {
            let bytes: [u8; 32] = raw.as_slice().try_into().map_err(|_| Error::InvalidKey)?;
            Ok(Some(key_fingerprint(&SigningKey::from_bytes(&bytes))))
        }
        None => Ok(None),
    }
}

/// Load the initiator Ed25519 key from the OS keychain, or generate and store
/// a new one. Private bytes never cross this API boundary.
pub fn load_or_create_initiator(store: &dyn SecureStore) -> Result<SigningKey, Error> {
    if let Some(raw) = store.get(INITIATOR_ACCOUNT)? {
        let bytes: [u8; 32] = raw.as_slice().try_into().map_err(|_| Error::InvalidKey)?;
        return Ok(SigningKey::from_bytes(&bytes));
    }
    let mut bytes = [0u8; 32];
    OsRng.fill_bytes(&mut bytes);
    let key = SigningKey::from_bytes(&bytes);
    store.set(INITIATOR_ACCOUNT, &bytes)?;
    Ok(key)
}

#[cfg(feature = "os-keychain")]
use base64::{engine::general_purpose::STANDARD, Engine};

/// macOS Keychain / Windows Credential Manager / Linux Secret Service adapter.
#[cfg(feature = "os-keychain")]
pub struct OsKeychainStore {
    service: String,
}

#[cfg(feature = "os-keychain")]
impl OsKeychainStore {
    pub fn new(service: impl Into<String>) -> Self {
        Self {
            service: service.into(),
        }
    }
}

#[cfg(feature = "os-keychain")]
impl SecureStore for OsKeychainStore {
    fn get(&self, account: &str) -> Result<Option<Vec<u8>>, Error> {
        let entry =
            keyring::Entry::new(&self.service, account).map_err(|e| Error::Store(e.to_string()))?;
        match entry.get_password() {
            Ok(secret) => {
                let bytes = STANDARD
                    .decode(secret.as_bytes())
                    .map_err(|_| Error::InvalidKey)?;
                Ok(Some(bytes))
            }
            Err(keyring::Error::NoEntry) => Ok(None),
            Err(error) => Err(Error::Store(error.to_string())),
        }
    }

    fn set(&self, account: &str, secret: &[u8]) -> Result<(), Error> {
        let entry =
            keyring::Entry::new(&self.service, account).map_err(|e| Error::Store(e.to_string()))?;
        entry
            .set_password(&STANDARD.encode(secret))
            .map_err(|e| Error::Store(e.to_string()))
    }

    fn delete(&self, account: &str) -> Result<(), Error> {
        let entry =
            keyring::Entry::new(&self.service, account).map_err(|e| Error::Store(e.to_string()))?;
        match entry.delete_credential() {
            Ok(()) | Err(keyring::Error::NoEntry) => Ok(()),
            Err(error) => Err(Error::Store(error.to_string())),
        }
    }
}
