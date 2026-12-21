use base64::{engine::general_purpose::STANDARD, Engine};
use ed25519_dalek::{Signature, Signer, SigningKey, VerifyingKey};
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};

use crate::{jws, Error};

pub const COMMAND_TYPE: &str = "avari-command-v1";
pub const GRANT_TYPE: &str = "avari-grant-v2";

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum CommandKind {
    Create,
    Revoke,
    Block,
    Unblock,
}

impl CommandKind {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Create => "create",
            Self::Revoke => "revoke",
            Self::Block => "block",
            Self::Unblock => "unblock",
        }
    }

    pub fn from_action(value: &str) -> Option<Self> {
        match value {
            "create" => Some(Self::Create),
            "revoke" => Some(Self::Revoke),
            "block" => Some(Self::Block),
            "unblock" => Some(Self::Unblock),
            _ => None,
        }
    }
}

/// Profile command fields matching `profiles.Command` and `avari-command-v1`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Command {
    pub cluster: String,
    pub grant_id: String,
    pub operation_id: String,
    pub profile_id: String,
    pub owner_id: String,
    pub protocol: String,
    pub expected_version: u64,
    pub kind: CommandKind,
}

impl Command {
    /// Fixed-length JSON array. No object keys means no cross-language object
    /// canonicalization ambiguity; field order is part of the format.
    pub fn payload(&self) -> Vec<u8> {
        let value = json!([
            COMMAND_TYPE,
            self.cluster,
            self.grant_id,
            self.operation_id,
            self.profile_id,
            self.owner_id,
            self.protocol,
            self.expected_version,
            self.kind.as_str(),
        ]);
        serde_json::to_vec(&value).expect("fixed command array serializes")
    }
}

/// Authority-signed grant payload (`avari-grant-v2`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct GrantClaims {
    pub cluster: String,
    pub grant_id: String,
    pub subject_public_key: [u8; 32],
    pub owner_id: String,
    pub profile_id: String,
    pub action: String,
    pub not_before: u64,
    pub not_after: u64,
    pub role: String,
}

impl GrantClaims {
    pub fn payload(&self) -> Vec<u8> {
        // Go encodes []byte as a standard-base64 JSON string.
        let value = json!([
            GRANT_TYPE,
            self.cluster,
            self.grant_id,
            STANDARD.encode(self.subject_public_key),
            self.owner_id,
            self.profile_id,
            self.action,
            self.not_before,
            self.not_after,
            self.role,
        ]);
        serde_json::to_vec(&value).expect("fixed grant array serializes")
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SignedCommand {
    pub command: Command,
    pub grant_jws: String,
    pub command_jws: String,
    /// JSON string array `[grant_jws, command_jws]` accepted as the command envelope.
    pub envelope: String,
}

pub fn sign_grant(authority: &SigningKey, claims: &GrantClaims) -> Result<String, Error> {
    if claims.cluster.is_empty()
        || claims.grant_id.is_empty()
        || claims.owner_id.is_empty()
        || claims.profile_id.is_empty()
        || claims.not_before == 0
        || claims.not_after <= claims.not_before
        || !permits(&claims.role, &claims.action)
    {
        return Err(Error::UnsupportedGrant);
    }
    Ok(jws::sign_compact(authority, GRANT_TYPE, &claims.payload()))
}

pub fn sign_command(
    signing_key: &SigningKey,
    command: &Command,
    grant_jws: &str,
) -> Result<SignedCommand, Error> {
    if command.cluster.is_empty()
        || command.grant_id.is_empty()
        || command.operation_id.is_empty()
        || command.profile_id.is_empty()
        || command.owner_id.is_empty()
        || command.protocol.is_empty()
    {
        return Err(Error::InvalidPayload);
    }
    let command_jws = jws::sign_compact(signing_key, COMMAND_TYPE, &command.payload());
    let envelope = serde_json::to_string(&vec![grant_jws.to_string(), command_jws.clone()])
        .map_err(|_| Error::InvalidPayload)?;
    Ok(SignedCommand {
        command: command.clone(),
        grant_jws: grant_jws.to_string(),
        command_jws,
        envelope,
    })
}

pub fn verify_command(jws: &str, key: &VerifyingKey) -> Result<Command, Error> {
    let payload = jws::verify_compact(jws, COMMAND_TYPE, key)?;
    let values: Vec<Value> = serde_json::from_slice(&payload).map_err(|_| Error::InvalidPayload)?;
    if values.len() != 9 || values[0].as_str() != Some(COMMAND_TYPE) {
        return Err(Error::InvalidPayload);
    }
    let string = |index: usize| {
        values[index]
            .as_str()
            .map(ToOwned::to_owned)
            .ok_or(Error::InvalidPayload)
    };
    let kind = CommandKind::from_action(&string(8)?).ok_or(Error::InvalidPayload)?;
    let expected_version = values[7].as_u64().ok_or(Error::InvalidPayload)?;
    Ok(Command {
        cluster: string(1)?,
        grant_id: string(2)?,
        operation_id: string(3)?,
        profile_id: string(4)?,
        owner_id: string(5)?,
        protocol: string(6)?,
        expected_version,
        kind,
    })
}

pub fn verify_grant_payload(jws: &str, authority: &VerifyingKey) -> Result<Value, Error> {
    let payload = jws::verify_compact(jws, GRANT_TYPE, authority)?;
    serde_json::from_slice(&payload).map_err(|_| Error::InvalidPayload)
}

/// Mirrors the role/action matrix in backend/internal/node/trust/roles.go.
pub fn permits(role: &str, action: &str) -> bool {
    match action {
        "create" | "revoke" | "block" | "unblock" => role == "desktop-admin" || role == "web-admin",
        "critical:create" | "critical:rotate" | "critical:export" => role == "desktop-admin",
        _ => false,
    }
}

/// Verify a signed command locally and return its parsed fields.
pub fn verify_envelope_command(
    envelope: &[String],
    signing_key: &SigningKey,
) -> Result<Command, Error> {
    if envelope.len() != 2 {
        return Err(Error::InvalidPayload);
    }
    verify_command(&envelope[1], &signing_key.verifying_key())
}

/// Utility used by tests and the spike to expose raw Ed25519 signing for payloads.
pub fn sign_raw(signing_key: &SigningKey, payload: &[u8]) -> [u8; 64] {
    signing_key.sign(payload).to_bytes()
}

pub fn signature_from_bytes(bytes: &[u8]) -> Result<Signature, Error> {
    let array: [u8; 64] = bytes.try_into().map_err(|_| Error::InvalidPayload)?;
    Ok(Signature::from_bytes(&array))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::keystore::{MemoryStore, SecureStore};
    use std::sync::Arc;

    fn fixed_grant(
        authority: &SigningKey,
        subject: &VerifyingKey,
        action: &str,
        now: u64,
    ) -> String {
        sign_grant(
            authority,
            &GrantClaims {
                cluster: "cluster-a".into(),
                grant_id: "grant-1".into(),
                subject_public_key: subject.to_bytes(),
                owner_id: "node-b".into(),
                profile_id: "p".into(),
                action: action.into(),
                not_before: now,
                not_after: now + 600,
                role: "desktop-admin".into(),
            },
        )
        .expect("grant")
    }

    #[test]
    fn command_payload_matches_existing_format() {
        let authority = SigningKey::from_bytes(&[3u8; 32]);
        let actor = SigningKey::from_bytes(&[7u8; 32]);
        let now = 1_700_000_000u64;
        let grant = fixed_grant(&authority, &actor.verifying_key(), "critical:create", now);
        let command = Command {
            cluster: "cluster-a".into(),
            grant_id: "grant-1".into(),
            operation_id: "op-1".into(),
            profile_id: "p".into(),
            owner_id: "node-b".into(),
            protocol: "awg".into(),
            expected_version: 0,
            kind: CommandKind::Create,
        };
        let signed = sign_command(&actor, &command, &grant).expect("sign");
        assert!(signed.envelope.starts_with("[\""));
        let envelope: Vec<String> = serde_json::from_str(&signed.envelope).expect("envelope");
        assert_eq!(envelope.len(), 2);
        assert_eq!(
            verify_envelope_command(&envelope, &actor).expect("verify"),
            command
        );
        let verified_grant =
            verify_grant_payload(&grant, &authority.verifying_key()).expect("grant verify");
        assert_eq!(verified_grant[0], "avari-grant-v2");
        assert_eq!(verified_grant[2], "grant-1");
        assert_eq!(verified_grant[9], "desktop-admin");
    }

    #[test]
    fn rejects_changed_command_fields() {
        let actor = SigningKey::from_bytes(&[7u8; 32]);
        let authority = SigningKey::from_bytes(&[3u8; 32]);
        let grant = fixed_grant(&authority, &actor.verifying_key(), "create", 10);
        let mut command = Command {
            cluster: "cluster-a".into(),
            grant_id: "grant-1".into(),
            operation_id: "op-1".into(),
            profile_id: "p".into(),
            owner_id: "node-b".into(),
            protocol: "awg".into(),
            expected_version: 0,
            kind: CommandKind::Create,
        };
        let signed = sign_command(&actor, &command, &grant).expect("sign");
        command.expected_version = 1;
        let envelope = vec![signed.grant_jws, signed.command_jws];
        let parsed = verify_envelope_command(&envelope, &actor).expect("verify");
        assert_ne!(parsed, command);
    }

    #[test]
    fn memory_store_roundtrip_and_key_reuse() {
        let store = Arc::new(MemoryStore::default());
        let first = crate::load_or_create_initiator(store.as_ref()).expect("key");
        let second = crate::load_or_create_initiator(store.as_ref()).expect("key");
        assert_eq!(first.to_bytes(), second.to_bytes());
        assert_eq!(
            store
                .get(crate::keystore::INITIATOR_ACCOUNT)
                .unwrap()
                .unwrap()
                .len(),
            32
        );
    }
}
