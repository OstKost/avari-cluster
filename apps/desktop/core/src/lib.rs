//! Security and FR-12 core for the Desktop Admin Tauri spike.
//!
//! The crate has no Tauri or HTTP dependencies. It models the parts that must
//! stay outside the webview: initiator key storage, compact EdDSA JWS for the
//! existing `avari-command-v1` / `avari-grant-v2` formats, local authorization
//! preflight and the API-node failover state machine.
//!
//! Local checks are a UX guard only. Node and Owner verify the signature,
//! grant, revocation and trust freshness independently.

pub mod command;
pub mod failover;
pub mod jws;
pub mod keystore;
pub mod trust;

pub use command::{sign_command, sign_grant, Command, CommandKind, GrantClaims, SignedCommand};
pub use failover::{
    ApiFailover, ApiNode, FailoverEvent, FailoverMode, FailoverNotice, SwitchRecord,
};
pub use jws::{sign_compact, verify_compact};
pub use keystore::{
    key_fingerprint, load_or_create_initiator, stored_key_fingerprint, MemoryStore, SecureStore,
    INITIATOR_ACCOUNT,
};
pub use trust::{authorize_command, trust_is_fresh, ConnectionContext, DenyReason, GrantSummary};

use thiserror::Error;

#[derive(Debug, Error, PartialEq, Eq)]
pub enum Error {
    #[error("invalid key material")]
    InvalidKey,
    #[error("store error: {0}")]
    Store(String),
    #[error("invalid JWS")]
    InvalidJws,
    #[error("invalid command or grant payload")]
    InvalidPayload,
    #[error("unsupported role/action")]
    UnsupportedGrant,
    #[error("failover: {0}")]
    Failover(String),
}
