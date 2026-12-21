use base64::{engine::general_purpose::URL_SAFE_NO_PAD, Engine};
use ed25519_dalek::{Signature, Signer, SigningKey, Verifier, VerifyingKey};
use serde_json::Value;

use crate::Error;

/// Sign a payload as a compact JWS with an Ed25519 key.
///
/// Protected header contains only `alg` and `typ`, matching the restrictions
/// in backend/internal/node/trust/verifier.go. The payload is signed as-is;
/// callers pass canonical JSON bytes produced by the command module.
pub fn sign_compact(signing_key: &SigningKey, typ: &str, payload: &[u8]) -> String {
    let header = serde_json::json!({ "alg": "EdDSA", "typ": typ }).to_string();
    let header_part = URL_SAFE_NO_PAD.encode(header.as_bytes());
    let payload_part = URL_SAFE_NO_PAD.encode(payload);
    let signing_input = format!("{header_part}.{payload_part}");
    let signature: Signature = signing_key.sign(signing_input.as_bytes());
    let signature_part = URL_SAFE_NO_PAD.encode(signature.to_bytes());
    format!("{signing_input}.{signature_part}")
}

/// Verify a compact EdDSA JWS and return its payload bytes.
pub fn verify_compact(token: &str, typ: &str, key: &VerifyingKey) -> Result<Vec<u8>, Error> {
    let mut parts = token.split('.');
    let header_part = parts.next().ok_or(Error::InvalidJws)?;
    let payload_part = parts.next().ok_or(Error::InvalidJws)?;
    let signature_part = parts.next().ok_or(Error::InvalidJws)?;
    if parts.next().is_some()
        || header_part.is_empty()
        || payload_part.is_empty()
        || signature_part.is_empty()
    {
        return Err(Error::InvalidJws);
    }

    let header_bytes = URL_SAFE_NO_PAD
        .decode(header_part)
        .map_err(|_| Error::InvalidJws)?;
    let header: Value = serde_json::from_slice(&header_bytes).map_err(|_| Error::InvalidJws)?;
    let Some(object) = header.as_object() else {
        return Err(Error::InvalidJws);
    };
    if object.len() != 2
        || object.get("alg").and_then(Value::as_str) != Some("EdDSA")
        || object.get("typ").and_then(Value::as_str) != Some(typ)
    {
        return Err(Error::InvalidJws);
    }

    let signature_bytes = URL_SAFE_NO_PAD
        .decode(signature_part)
        .map_err(|_| Error::InvalidJws)?;
    let signature_array: [u8; 64] = signature_bytes.try_into().map_err(|_| Error::InvalidJws)?;
    let signature = Signature::from_bytes(&signature_array);
    let signing_input = format!("{header_part}.{payload_part}");
    key.verify(signing_input.as_bytes(), &signature)
        .map_err(|_| Error::InvalidJws)?;
    URL_SAFE_NO_PAD
        .decode(payload_part)
        .map_err(|_| Error::InvalidJws)
}

#[cfg(test)]
mod tests {
    use super::*;
    use ed25519_dalek::SigningKey;

    #[test]
    fn compact_jws_roundtrip_and_tamper_rejection() {
        let key = SigningKey::from_bytes(&[7u8; 32]);
        let token = sign_compact(&key, "avari-test-v1", br#"["a",1]"#);
        let verified =
            verify_compact(&token, "avari-test-v1", &key.verifying_key()).expect("verify");
        assert_eq!(verified, br#"["a",1]"#);
        assert_eq!(
            verify_compact(&token, "wrong", &key.verifying_key()),
            Err(Error::InvalidJws)
        );
        let mut parts: Vec<&str> = token.split('.').collect();
        parts[1] = "W10"; // "[]"
        let tampered = parts.join(".");
        assert!(verify_compact(&tampered, "avari-test-v1", &key.verifying_key()).is_err());
    }
}
