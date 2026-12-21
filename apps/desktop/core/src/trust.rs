use serde::{Deserialize, Serialize};

use crate::command::{permits, Command, CommandKind};

/// Pilot freshness bound from Security ADR / OQ-09. This is a UX preflight
/// value, not a substitute for Node-side checkpoint verification.
pub const PILOT_TRUST_MAX_AGE_SECS: u64 = 300;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct GrantSummary {
    pub cluster: String,
    pub grant_id: String,
    pub owner_id: String,
    pub profile_id: String,
    pub role: String,
    pub action: String,
    pub not_before: u64,
    pub not_after: u64,
    #[serde(default)]
    pub revoked: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ConnectionContext {
    pub connected: bool,
    pub trust_verified_at: Option<u64>,
    pub now: u64,
}

pub fn trust_is_fresh(verified_at: Option<u64>, now: u64) -> bool {
    match verified_at {
        Some(at) => now >= at && now.saturating_sub(at) <= PILOT_TRUST_MAX_AGE_SECS,
        None => false,
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum DenyReason {
    NotDesktopAdmin,
    UnsupportedGrant,
    ClusterMismatch,
    GrantNotYetValid,
    GrantExpired,
    GrantRevoked,
    ActionNotPermitted,
    OwnerMismatch,
    ProfileMismatch,
    NoConnection,
    TrustStale,
}

impl DenyReason {
    pub fn message(self) -> &'static str {
        match self {
            Self::NotDesktopAdmin => {
                "Роль не позволяет выполнять критические действия Desktop Admin"
            }
            Self::UnsupportedGrant => "Полномочие не разрешает это действие",
            Self::ClusterMismatch => "Полномочие выдано для другого кластера",
            Self::GrantNotYetValid => "Полномочие ещё не вступило в силу",
            Self::GrantExpired => "Срок действия полномочия истёк",
            Self::GrantRevoked => "Полномочие отозвано",
            Self::ActionNotPermitted => "Действие не входит в выданное полномочие",
            Self::OwnerMismatch => "Полномочие выдано для другого Owner",
            Self::ProfileMismatch => "Полномочие выдано для другого профиля",
            Self::NoConnection => "Нет подтверждённой связи с API-узлом",
            Self::TrustStale => "Доверие устарело: критическое действие недоступно",
        }
    }
}

/// Local preflight before signing. Node and Owner repeat all checks
/// independently, including revocation and freshness.
pub fn authorize_command(
    grant: &GrantSummary,
    command: &Command,
    connection: &ConnectionContext,
) -> Result<(), DenyReason> {
    if grant.role != "desktop-admin" {
        return Err(DenyReason::NotDesktopAdmin);
    }
    if !permits(&grant.role, &grant.action) {
        return Err(DenyReason::UnsupportedGrant);
    }
    if grant.cluster != command.cluster || grant.grant_id != command.grant_id {
        return Err(DenyReason::ClusterMismatch);
    }
    if grant.revoked {
        return Err(DenyReason::GrantRevoked);
    }
    if connection.now < grant.not_before {
        return Err(DenyReason::GrantNotYetValid);
    }
    if connection.now >= grant.not_after {
        return Err(DenyReason::GrantExpired);
    }
    if grant.owner_id != command.owner_id {
        return Err(DenyReason::OwnerMismatch);
    }
    if grant.profile_id != command.profile_id {
        return Err(DenyReason::ProfileMismatch);
    }

    let kind = command.kind.as_str();
    let critical = match grant.action.as_str() {
        action if action == kind => false,
        action if action == format!("critical:{kind}") => true,
        _ => return Err(DenyReason::ActionNotPermitted),
    };
    if !connection.connected || !is_known_action(command.kind) {
        return Err(DenyReason::NoConnection);
    }
    if critical && !trust_is_fresh(connection.trust_verified_at, connection.now) {
        return Err(DenyReason::TrustStale);
    }
    Ok(())
}

fn is_known_action(kind: CommandKind) -> bool {
    matches!(
        kind,
        CommandKind::Create | CommandKind::Revoke | CommandKind::Block | CommandKind::Unblock
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::command::{sign_command, sign_grant, GrantClaims};
    use ed25519_dalek::SigningKey;

    fn command() -> Command {
        Command {
            cluster: "cluster-a".into(),
            grant_id: "grant-1".into(),
            operation_id: "op-1".into(),
            profile_id: "p".into(),
            owner_id: "node-b".into(),
            protocol: "awg".into(),
            expected_version: 0,
            kind: CommandKind::Create,
        }
    }
    fn grant(action: &str) -> GrantSummary {
        GrantSummary {
            cluster: "cluster-a".into(),
            grant_id: "grant-1".into(),
            owner_id: "node-b".into(),
            profile_id: "p".into(),
            role: "desktop-admin".into(),
            action: action.into(),
            not_before: 100,
            not_after: 1000,
            revoked: false,
        }
    }
    fn ctx(now: u64, trust: Option<u64>, connected: bool) -> ConnectionContext {
        ConnectionContext {
            connected,
            trust_verified_at: trust,
            now,
        }
    }

    #[test]
    fn critical_action_allows_fresh_trust_only() {
        let g = grant("critical:create");
        let c = command();
        assert_eq!(
            authorize_command(&g, &c, &ctx(350, Some(140), true)),
            Ok(())
        );
        assert_eq!(
            authorize_command(&g, &c, &ctx(350, Some(49), true)),
            Err(DenyReason::TrustStale)
        );
        assert_eq!(
            authorize_command(&g, &c, &ctx(350, None, true)),
            Err(DenyReason::TrustStale)
        );
        assert_eq!(
            authorize_command(&g, &c, &ctx(350, Some(140), false)),
            Err(DenyReason::NoConnection)
        );
    }

    #[test]
    fn ordinary_grant_does_not_require_fresh_trust_but_requires_connection() {
        let g = grant("create");
        let c = command();
        assert_eq!(authorize_command(&g, &c, &ctx(350, None, true)), Ok(()));
        assert_eq!(
            authorize_command(&g, &c, &ctx(350, None, false)),
            Err(DenyReason::NoConnection)
        );
        assert_eq!(
            authorize_command(&g, &c, &ctx(1000, Some(999), true)),
            Err(DenyReason::GrantExpired)
        );
        let mut revoked = g.clone();
        revoked.revoked = true;
        assert_eq!(
            authorize_command(&revoked, &c, &ctx(150, Some(140), true)),
            Err(DenyReason::GrantRevoked)
        );
    }

    #[test]
    fn scope_and_role_are_enforced() {
        let c = command();
        let mut g = grant("critical:create");
        g.cluster = "other".into();
        assert_eq!(
            authorize_command(&g, &c, &ctx(150, Some(140), true)),
            Err(DenyReason::ClusterMismatch)
        );
        let mut g = grant("critical:create");
        g.role = "web-admin".into();
        assert_eq!(
            authorize_command(&g, &c, &ctx(150, Some(140), true)),
            Err(DenyReason::NotDesktopAdmin)
        );
        let g = grant("revoke");
        assert_eq!(
            authorize_command(&g, &c, &ctx(150, Some(140), true)),
            Err(DenyReason::ActionNotPermitted)
        );
    }

    #[test]
    fn fixed_vector_matches_grant_and_command_formats() {
        let authority = SigningKey::from_bytes(&[3u8; 32]);
        let actor = SigningKey::from_bytes(&[7u8; 32]);
        let claims = GrantClaims {
            cluster: "cluster-a".into(),
            grant_id: "grant-1".into(),
            subject_public_key: actor.verifying_key().to_bytes(),
            owner_id: "node-b".into(),
            profile_id: "p".into(),
            action: "critical:create".into(),
            not_before: 100,
            not_after: 200,
            role: "desktop-admin".into(),
        };
        let grant_jws = sign_grant(&authority, &claims).expect("grant");
        let command = command();
        let signed = sign_command(&actor, &command, &grant_jws).expect("command");
        assert_eq!(signed.command.operation_id, "op-1");
    }
}
