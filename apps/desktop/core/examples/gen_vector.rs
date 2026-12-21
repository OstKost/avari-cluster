//! Generates the cross-language Desktop command vector.
//!
//! Run from the repository root:
//!   cargo run --manifest-path apps/desktop/core/Cargo.toml --example gen_vector \
//!     > backend/internal/node/trust/testdata/desktop-command-vector.json
//!
//! The Go test in backend/internal/node/trust verifies this vector against the
//! existing avari-command-v1 / avari-grant-v2 parser.

use avari_desktop_core::command::{sign_command, sign_grant, Command, CommandKind, GrantClaims};
use base64::{engine::general_purpose::STANDARD, Engine};
use ed25519_dalek::SigningKey;

fn main() {
    let authority = SigningKey::from_bytes(&[3u8; 32]);
    let actor = SigningKey::from_bytes(&[7u8; 32]);
    let now = 1_700_000_000u64;
    let claims = GrantClaims {
        cluster: "cluster-a".into(),
        grant_id: "grant-desktop-1".into(),
        subject_public_key: actor.verifying_key().to_bytes(),
        owner_id: "node-b".into(),
        profile_id: "p".into(),
        action: "critical:create".into(),
        not_before: now,
        not_after: now + 600,
        role: "desktop-admin".into(),
    };
    let grant_jws = sign_grant(&authority, &claims).expect("grant");
    let command = Command {
        cluster: "cluster-a".into(),
        grant_id: "grant-desktop-1".into(),
        operation_id: "op-desktop-1".into(),
        profile_id: "p".into(),
        owner_id: "node-b".into(),
        protocol: "awg".into(),
        expected_version: 0,
        kind: CommandKind::Create,
    };
    let signed = sign_command(&actor, &command, &grant_jws).expect("command");
    let fixture = serde_json::json!({
        "authority_public_key": STANDARD.encode(authority.verifying_key().to_bytes()),
        "actor_public_key": STANDARD.encode(actor.verifying_key().to_bytes()),
        "grant_jws": signed.grant_jws,
        "command_jws": signed.command_jws,
        "envelope": signed.envelope,
        "not_before": claims.not_before,
        "not_after": claims.not_after,
        "command": {
            "cluster": command.cluster,
            "grant_id": command.grant_id,
            "operation_id": command.operation_id,
            "profile_id": command.profile_id,
            "owner_id": command.owner_id,
            "protocol": command.protocol,
            "expected_version": command.expected_version,
            "kind": command.kind.as_str(),
        }
    });
    println!(
        "{}",
        serde_json::to_string_pretty(&fixture).expect("fixture json")
    );
}
