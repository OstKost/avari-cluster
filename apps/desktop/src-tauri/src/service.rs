use std::time::{SystemTime, UNIX_EPOCH};

use avari_desktop_core::command::{
    sign_command, sign_grant, Command, CommandKind, GrantClaims, SignedCommand,
};
use avari_desktop_core::keystore::{
    load_or_create_initiator, stored_key_fingerprint, MemoryStore, SecureStore,
};
use avari_desktop_core::trust::GrantSummary;
use avari_desktop_core::{
    authorize_command, key_fingerprint, trust_is_fresh, ApiFailover, ApiNode, ConnectionContext,
    FailoverEvent, FailoverMode, FailoverNotice, SwitchRecord,
};
use base64::{engine::general_purpose::STANDARD, Engine};
use ed25519_dalek::SigningKey;
use serde::Serialize;

pub const SPIKE_CLUSTER: &str = "spike-cluster";
pub const SPIKE_OWNER: &str = "node-b";
pub const SPIKE_PROFILE: &str = "profile-demo";
pub const SPIKE_PROTOCOL: &str = "awg";
pub const SPIKE_GRANT_ID: &str = "grant-desktop-exit-switch";
pub const SPIKE_GRANT_TTL_SECS: u64 = 600;
/// Synthetic authority seed. It exists only in this spike to produce a valid
/// `avari-grant-v2` fixture without a live authority. Never reuse in product.
pub const SPIKE_AUTHORITY_SEED: [u8; 32] = [0x42; 32];

pub fn unix_now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0)
}

#[derive(Debug, Clone, Serialize)]
pub struct SignedInfo {
    pub operation_id: String,
    pub title: String,
    pub cluster: String,
    pub grant_id: String,
    pub profile_id: String,
    pub owner_id: String,
    pub protocol: String,
    pub expected_version: u64,
    pub key_fingerprint: String,
    pub signed_at: u64,
    pub envelope_bytes: usize,
    pub grant_jws_bytes: usize,
    pub command_jws_bytes: usize,
    pub command_jws_prefix: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct PendingOperationView {
    pub operation_id: String,
    pub title: String,
    pub signed_at: u64,
    pub signed: SignedInfo,
}

#[derive(Debug, Clone, Serialize)]
pub struct KeyView {
    pub storage: &'static str,
    pub exists: bool,
    pub fingerprint: Option<String>,
}

#[derive(Debug, Clone, Serialize)]
pub struct PreflightView {
    pub connected: bool,
    pub trust_fresh: bool,
    pub critical_allowed: bool,
    pub reason: Option<String>,
    pub pending_exists: bool,
}

#[derive(Debug, Clone, Serialize)]
pub struct TrustView {
    pub verified_at: Option<u64>,
    pub fresh: bool,
    pub max_age_secs: u64,
}

#[derive(Debug, Clone, Serialize)]
pub struct UiState {
    pub adapter: &'static str,
    pub cluster: &'static str,
    pub mode: FailoverMode,
    pub current: String,
    pub pinned: Option<String>,
    pub nodes: Vec<ApiNode>,
    pub notice: Option<FailoverNotice>,
    pub switch_log: Vec<SwitchRecord>,
    pub pending_operation: Option<PendingOperationView>,
    pub last_signed: Option<SignedInfo>,
    pub reauth_required: bool,
    pub trust: TrustView,
    pub key: KeyView,
    pub preflight: PreflightView,
    pub authority_public_key: String,
    pub last_event: Option<String>,
    pub now: u64,
}

struct PendingOperation {
    operation_id: String,
    title: String,
    signed_at: u64,
    /// Kept in the Rust core for a future authorized HTTP send; never serialized to the webview.
    #[allow(dead_code)]
    signed: SignedCommand,
    info: SignedInfo,
}

pub struct DesktopService {
    store: Box<dyn SecureStore + Send + Sync>,
    failover: ApiFailover,
    trust_verified_at: Option<u64>,
    pending: Option<PendingOperation>,
    last_signed: Option<SignedInfo>,
    authority_seed: [u8; 32],
    last_event: Option<String>,
}

impl DesktopService {
    /// Tauri application state: OS keychain is the only production store used by the shell.
    pub fn new() -> Self {
        use avari_desktop_core::keystore::OsKeychainStore;
        Self::with_store(Box::new(OsKeychainStore::new("dev.avari.desktop.spike")))
    }

    pub fn with_store(store: Box<dyn SecureStore + Send + Sync>) -> Self {
        let now = unix_now();
        let nodes = vec![
            ApiNode {
                id: "a".into(),
                label: "Узел A · Entry A".into(),
                rtt_ms: 24,
                online: true,
                trusted: true,
            },
            ApiNode {
                id: "b".into(),
                label: "Узел B · Entry B".into(),
                rtt_ms: 38,
                online: true,
                trusted: true,
            },
            ApiNode {
                id: "c".into(),
                label: "Узел C · Exit A".into(),
                rtt_ms: 61,
                online: true,
                trusted: true,
            },
        ];
        let mut service = Self {
            store,
            failover: ApiFailover::new(nodes, "a", FailoverMode::Auto),
            trust_verified_at: Some(now),
            pending: None,
            last_signed: None,
            authority_seed: SPIKE_AUTHORITY_SEED,
            last_event: None,
        };
        service.last_event =
            Some("Спайк готов. Ключ создаётся при первой подписи и хранится в OS keychain.".into());
        service
    }

    fn authority(&self) -> SigningKey {
        SigningKey::from_bytes(&self.authority_seed)
    }

    pub fn ui_state(&self) -> UiState {
        let now = unix_now();
        let connected = self.failover.is_connected();
        let fresh = trust_is_fresh(self.trust_verified_at, now);
        let pending_exists = self.pending.is_some();
        let critical_allowed = connected && fresh;
        let reason = if pending_exists {
            Some("Критическая операция уже подписана и ожидает подтверждённого результата. Повтор не создаёт вторую операцию.".into())
        } else if !connected {
            Some("Нет подтверждённой связи с API-узлом.".into())
        } else if !fresh {
            Some(
                "Доверие устарело: критическое действие недоступно до нового подтверждения.".into(),
            )
        } else {
            None
        };
        let fingerprint = stored_key_fingerprint(self.store.as_ref()).ok().flatten();
        let authority = self.authority();
        UiState {
            adapter: "Tauri v2 spike · synthetic authority, no network",
            cluster: SPIKE_CLUSTER,
            mode: self.failover.mode,
            current: self.failover.current.clone(),
            pinned: self.failover.pinned.clone(),
            nodes: self.failover.nodes.clone(),
            notice: self.failover.notice.clone(),
            switch_log: self.failover.switch_log.clone(),
            pending_operation: self.pending.as_ref().map(|p| PendingOperationView {
                operation_id: p.operation_id.clone(),
                title: p.title.clone(),
                signed_at: p.signed_at,
                signed: p.info.clone(),
            }),
            last_signed: self.last_signed.clone(),
            reauth_required: self.failover.reauth_required,
            trust: TrustView {
                verified_at: self.trust_verified_at,
                fresh,
                max_age_secs: avari_desktop_core::trust::PILOT_TRUST_MAX_AGE_SECS,
            },
            key: KeyView {
                storage: "OS keychain",
                exists: fingerprint.is_some(),
                fingerprint,
            },
            preflight: PreflightView {
                connected,
                trust_fresh: fresh,
                critical_allowed,
                reason,
                pending_exists,
            },
            authority_public_key: STANDARD.encode(authority.verifying_key().to_bytes()),
            last_event: self.last_event.clone(),
            now,
        }
    }

    fn next_operation_id() -> String {
        // Stable for the lifetime of the pending operation; collision risk is
        // irrelevant for a single local operator, but the value is persisted in
        // PendingOperation so retries and failover keep it unchanged.
        let nanos = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map(|d| d.as_nanos())
            .unwrap_or(0);
        format!("op-desktop-{:08x}", (nanos as u32) ^ ((nanos >> 32) as u32))
    }

    /// Sign the synthetic critical command "Переключить Exit" with the
    /// OS-keychain initiator key. The private key never leaves this method.
    pub fn sign_exit_switch(&mut self) -> Result<UiState, String> {
        if self.pending.is_some() {
            self.last_event = Some(
                "Операция уже подписана: используется тот же стабильный ID, повтор не создаёт вторую операцию.".into(),
            );
            return Ok(self.ui_state());
        }
        let now = unix_now();
        let connected = self.failover.is_connected();
        let key = load_or_create_initiator(self.store.as_ref())
            .map_err(|e| format!("OS keychain: {e}"))?;
        let subject = key.verifying_key().to_bytes();
        let grant_id = SPIKE_GRANT_ID;
        let claims = GrantClaims {
            cluster: SPIKE_CLUSTER.into(),
            grant_id: grant_id.into(),
            subject_public_key: subject,
            owner_id: SPIKE_OWNER.into(),
            profile_id: SPIKE_PROFILE.into(),
            action: "critical:create".into(),
            not_before: now,
            not_after: now + SPIKE_GRANT_TTL_SECS,
            role: "desktop-admin".into(),
        };
        let command = Command {
            cluster: SPIKE_CLUSTER.into(),
            grant_id: grant_id.into(),
            operation_id: Self::next_operation_id(),
            profile_id: SPIKE_PROFILE.into(),
            owner_id: SPIKE_OWNER.into(),
            protocol: SPIKE_PROTOCOL.into(),
            expected_version: 0,
            kind: CommandKind::Create,
        };
        let summary = GrantSummary {
            cluster: SPIKE_CLUSTER.into(),
            grant_id: grant_id.into(),
            owner_id: SPIKE_OWNER.into(),
            profile_id: SPIKE_PROFILE.into(),
            role: "desktop-admin".into(),
            action: "critical:create".into(),
            not_before: claims.not_before,
            not_after: claims.not_after,
            revoked: false,
        };
        let connection = ConnectionContext {
            connected,
            trust_verified_at: self.trust_verified_at,
            now,
        };
        authorize_command(&summary, &command, &connection)
            .map_err(|deny| deny.message().to_string())?;

        let grant_jws =
            sign_grant(&self.authority(), &claims).map_err(|e| format!("grant: {e}"))?;
        let signed = sign_command(&key, &command, &grant_jws).map_err(|e| format!("sign: {e}"))?;
        let info = SignedInfo {
            operation_id: command.operation_id.clone(),
            title: "Переключить Exit · Entry A → Exit B → Exit C".into(),
            cluster: command.cluster.clone(),
            grant_id: command.grant_id.clone(),
            profile_id: command.profile_id.clone(),
            owner_id: command.owner_id.clone(),
            protocol: command.protocol.clone(),
            expected_version: command.expected_version,
            key_fingerprint: key_fingerprint(&key),
            signed_at: now,
            envelope_bytes: signed.envelope.len(),
            grant_jws_bytes: signed.grant_jws.len(),
            command_jws_bytes: signed.command_jws.len(),
            command_jws_prefix: signed.command_jws.chars().take(32).collect(),
        };
        self.failover.pending_operation_id = Some(command.operation_id.clone());
        self.last_signed = Some(info.clone());
        self.last_event = Some(format!(
            "Команда подписана ключом из OS keychain · {} байт конверта · операция {}",
            info.envelope_bytes, info.operation_id
        ));
        self.pending = Some(PendingOperation {
            operation_id: command.operation_id.clone(),
            title: info.title.clone(),
            signed_at: now,
            signed,
            info,
        });
        Ok(self.ui_state())
    }

    pub fn simulate_failure(&mut self, node_id: &str) -> UiState {
        let now = unix_now();
        let event = self.failover.on_failure(node_id, now);
        self.last_event = Some(match &event {
            FailoverEvent::Switched { from, to, reason } => {
                format!("API: {from} → {to} ({reason}). VPN-профиль и Owner не меняются; операция сохраняет ID.")
            }
            FailoverEvent::ConfirmationRequired { from, candidate } => {
                format!("{from} не отвечает. Требуется подтверждение переключения на {candidate}.")
            }
            FailoverEvent::PinnedBlocked { from, candidate } => match candidate {
                Some(c) => format!(
                    "{from} закреплён и не отвечает. Автопереключение заблокировано; доступен {c}."
                ),
                None => format!("{from} закреплён и не отвечает; резервных узлов нет."),
            },
            FailoverEvent::Offline { from } => {
                format!("{from} не отвечает; доверенных доступных узлов нет.")
            }
            FailoverEvent::OtherNodeUnavailable { node } => {
                format!("{node} недоступен, текущий API-узел не изменён.")
            }
            FailoverEvent::NodeRestored { node, .. } => format!("{node} снова доступен."),
            FailoverEvent::NoChange => "Состояние не изменилось.".into(),
        });
        self.ui_state()
    }

    pub fn simulate_restore(&mut self, node_id: &str) -> UiState {
        let event = self.failover.on_restore(node_id);
        self.last_event = Some(match &event {
            FailoverEvent::NodeRestored { node, can_return } => {
                if *can_return {
                    format!("{node} снова доступен. Автоматический возврат не выполняется; доступно ручное возвращение.")
                } else {
                    format!("{node} снова доступен.")
                }
            }
            _ => "Узел уже был доступен или не найден.".into(),
        });
        self.ui_state()
    }

    pub fn set_mode(&mut self, mode: FailoverMode) -> UiState {
        self.failover.set_mode(mode);
        self.last_event = Some(match mode {
            FailoverMode::Auto => {
                "FR-12: автоматическое переключение при отказе (пин блокирует авто).".into()
            }
            FailoverMode::Confirm => "FR-12: переключение только после подтверждения.".into(),
        });
        self.ui_state()
    }

    pub fn confirm_switch(&mut self, candidate: &str) -> Result<UiState, String> {
        let now = unix_now();
        match self.failover.confirm_switch(candidate, now) {
            Ok(event) => {
                self.last_event = Some(match event {
                    FailoverEvent::Switched { from, to, .. } => {
                        format!("API: {from} → {to} подтверждено вручную.")
                    }
                    _ => "Переключение не потребовалось.".into(),
                });
                Ok(self.ui_state())
            }
            Err(error) => Err(error),
        }
    }

    pub fn select_node(&mut self, node_id: &str) -> Result<UiState, String> {
        self.failover.select_manual(node_id, unix_now())?;
        self.last_event = Some(format!("{node_id} выбран вручную и закреплён."));
        Ok(self.ui_state())
    }

    pub fn choose_auto(&mut self) -> Result<UiState, String> {
        self.failover.choose_auto(unix_now())?;
        self.last_event =
            Some("Закрепление снято; выбран доступный узел с минимальным RTT.".into());
        Ok(self.ui_state())
    }

    pub fn clear_pin(&mut self) -> UiState {
        self.failover.clear_pin();
        self.last_event = Some("Закрепление снято.".into());
        self.ui_state()
    }

    pub fn return_to_node(&mut self, node_id: &str) -> Result<UiState, String> {
        self.failover.return_to(node_id, unix_now())?;
        self.last_event = Some(format!("Ручное возвращение на {node_id}; узел закреплён."));
        Ok(self.ui_state())
    }

    pub fn toggle_trust(&mut self) -> UiState {
        if self.trust_verified_at.is_some() {
            self.trust_verified_at = None;
            self.last_event =
                Some("Демо: доверие устарело, критические действия заблокированы.".into());
        } else {
            self.trust_verified_at = Some(unix_now());
            self.last_event = Some("Демо: подтверждение доверия обновлено.".into());
        }
        self.ui_state()
    }

    pub fn clear_pending_demo(&mut self) -> UiState {
        self.pending = None;
        self.failover.pending_operation_id = None;
        self.last_event = Some("Демо: ожидающая операция очищена без отправки в сеть.".into());
        self.ui_state()
    }

    pub fn reset_demo(&mut self) -> UiState {
        let store = std::mem::replace(&mut self.store, Box::new(MemoryStore::default()));
        let mut fresh = Self::with_store(store);
        fresh.last_event = Some("Демо сброшено. Ключ в OS keychain сохранён.".into());
        *self = fresh;
        self.ui_state()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use avari_desktop_core::keystore::MemoryStore;

    fn service() -> DesktopService {
        DesktopService::with_store(Box::new(MemoryStore::default()))
    }

    #[test]
    fn signs_and_keeps_same_operation_across_api_failover() {
        let mut s = service();
        let first = s.sign_exit_switch().expect("signed");
        let op_id = first.pending_operation.clone().unwrap().operation_id;
        assert!(first.preflight.pending_exists);
        assert_eq!(
            first.pending_operation.unwrap().signed.envelope_bytes > 100,
            true
        );

        // Retry must not create a second operation.
        let retry = s.sign_exit_switch().expect("idempotent");
        assert_eq!(retry.pending_operation.unwrap().operation_id, op_id);

        let switched = s.simulate_failure("a");
        assert_eq!(switched.current, "b");
        assert_eq!(switched.mode, FailoverMode::Auto);
        assert!(switched.pending_operation.unwrap().operation_id.eq(&op_id));
        assert!(switched.notice.as_ref().unwrap().mention_pending_operation);
    }

    #[test]
    fn stale_trust_and_missing_connection_block_signing() {
        let mut s = service();
        let stale = s.toggle_trust();
        assert!(!stale.trust.fresh);
        assert!(!stale.preflight.critical_allowed);
        let error = s.sign_exit_switch().unwrap_err();
        assert!(error.contains("Доверие устарело"), "{error}");

        let restored = s.toggle_trust();
        assert!(restored.trust.fresh);
        let signed = s.sign_exit_switch().expect("signed after trust restored");
        assert!(signed.pending_operation.is_some());
    }

    #[test]
    fn confirm_mode_requires_confirmation_and_pin_blocks_auto() {
        let mut s = service();
        s.set_mode(FailoverMode::Confirm);
        let lost = s.simulate_failure("a");
        assert_eq!(lost.current, "a");
        assert_eq!(lost.notice.as_ref().unwrap().kind, "lost");
        let resumed = s.confirm_switch("b").expect("confirmed");
        assert_eq!(resumed.current, "b");
        s.set_mode(FailoverMode::Auto);
        s.select_node("c").expect("pin c");
        let pinned = s.simulate_failure("c");
        assert_eq!(pinned.current, "c");
        assert_eq!(pinned.notice.as_ref().unwrap().kind, "pinned_blocked");
        let moved = s.confirm_switch("b").expect("manual confirm from pin");
        assert_eq!(moved.current, "b");
        assert_eq!(moved.pinned.as_deref(), Some("b"));
    }

    #[test]
    fn no_automatic_return_after_restore() {
        let mut s = service();
        let switched = s.simulate_failure("a");
        assert_eq!(switched.current, "b");
        let restored = s.simulate_restore("a");
        assert_eq!(restored.current, "b", "FR-12 sticky: no automatic return");
        let returned = s.return_to_node("a").expect("manual return");
        assert_eq!(returned.current, "a");
        assert_eq!(returned.pinned.as_deref(), Some("a"));
    }

    #[test]
    fn reset_demo_keeps_key_but_clears_pending() {
        let mut s = service();
        let signed = s.sign_exit_switch().expect("signed");
        assert!(signed.key.exists);
        s.simulate_failure("a");
        let reset = s.reset_demo();
        assert_eq!(reset.current, "a");
        assert!(!reset.preflight.pending_exists);
        assert!(reset.key.exists);
    }
}
