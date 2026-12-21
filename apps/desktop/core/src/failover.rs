use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum FailoverMode {
    Auto,
    Confirm,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ApiNode {
    pub id: String,
    pub label: String,
    pub rtt_ms: u32,
    pub online: bool,
    #[serde(default = "default_trusted")]
    pub trusted: bool,
}

fn default_trusted() -> bool {
    true
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SwitchRecord {
    pub from: String,
    pub to: String,
    /// auto | confirm | manual
    pub reason: String,
    pub at: u64,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct FailoverNotice {
    /// offline | lost | switching | auto_switched | confirmed_switched | pinned_blocked
    pub kind: String,
    pub from: String,
    pub to: Option<String>,
    pub message: String,
    pub mention_pending_operation: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum FailoverEvent {
    NoChange,
    OtherNodeUnavailable {
        node: String,
    },
    ConfirmationRequired {
        from: String,
        candidate: String,
    },
    PinnedBlocked {
        from: String,
        candidate: Option<String>,
    },
    Switched {
        from: String,
        to: String,
        reason: String,
    },
    Offline {
        from: String,
    },
    NodeRestored {
        node: String,
        can_return: bool,
    },
}

/// Client-side FR-12 state machine.
///
/// The spike reacts to explicit failure/restore events; health thresholds,
/// timeouts and cooldown belong to Client Connection ADR and are deliberately
/// not hidden inside this type. Switching API nodes never edits the pending
/// operation ID and never returns to the old node automatically.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ApiFailover {
    pub mode: FailoverMode,
    pub current: String,
    pub pinned: Option<String>,
    pub nodes: Vec<ApiNode>,
    pub switch_log: Vec<SwitchRecord>,
    pub notice: Option<FailoverNotice>,
    /// Operation ID that must survive API-node changes unchanged.
    pub pending_operation_id: Option<String>,
    /// Set when the next node rejects the session and the UI must re-authenticate.
    #[serde(default)]
    pub reauth_required: bool,
}

impl ApiFailover {
    pub fn new(nodes: Vec<ApiNode>, current: impl Into<String>, mode: FailoverMode) -> Self {
        Self {
            mode,
            current: current.into(),
            pinned: None,
            nodes,
            switch_log: Vec::new(),
            notice: None,
            pending_operation_id: None,
            reauth_required: false,
        }
    }

    pub fn current_node(&self) -> Option<&ApiNode> {
        self.nodes.iter().find(|n| n.id == self.current)
    }

    pub fn is_connected(&self) -> bool {
        self.current_node()
            .map(|n| n.online && n.trusted)
            .unwrap_or(false)
    }

    fn node(&self, id: &str) -> Option<&ApiNode> {
        self.nodes.iter().find(|n| n.id == id)
    }

    fn node_mut(&mut self, id: &str) -> Option<&mut ApiNode> {
        self.nodes.iter_mut().find(|n| n.id == id)
    }

    fn best_backup(&self, exclude: &str) -> Option<ApiNode> {
        self.nodes
            .iter()
            .filter(|n| n.online && n.trusted && n.id != exclude)
            .min_by_key(|n| (n.rtt_ms, n.id.clone()))
            .cloned()
    }

    /// Mark a node failed and apply the configured FR-12 policy.
    pub fn on_failure(&mut self, node_id: &str, now: u64) -> FailoverEvent {
        let Some(node) = self.node_mut(node_id) else {
            return FailoverEvent::NoChange;
        };
        if !node.online {
            return FailoverEvent::NoChange;
        }
        node.online = false;
        if node_id != self.current {
            return FailoverEvent::OtherNodeUnavailable {
                node: node_id.to_string(),
            };
        }

        let from = self.current.clone();
        let backup = self.best_backup(&from);
        if self.pinned.as_deref() == Some(from.as_str()) {
            let candidate = backup.map(|n| n.id);
            self.notice = Some(FailoverNotice {
                kind: "pinned_blocked".into(),
                from: from.clone(),
                to: candidate.clone(),
                message: format!(
                    "Связь с закреплённым {}, ждём ручного решения",
                    label_of(&self.nodes, &from)
                ),
                mention_pending_operation: self.pending_operation_id.is_some(),
            });
            return FailoverEvent::PinnedBlocked { from, candidate };
        }

        match (self.mode, backup) {
            (FailoverMode::Auto, Some(candidate)) => {
                let reason = "auto".to_string();
                self.apply_switch(&from, &candidate.id, &reason, now, "auto_switched");
                FailoverEvent::Switched {
                    from,
                    to: candidate.id,
                    reason,
                }
            }
            (_, Some(candidate)) => {
                self.notice = Some(FailoverNotice {
                    kind: "lost".into(),
                    from: from.clone(),
                    to: Some(candidate.id.clone()),
                    message:
                        "Соединение с API-узлом потеряно. Требуется подтверждение переключения."
                            .into(),
                    mention_pending_operation: self.pending_operation_id.is_some(),
                });
                FailoverEvent::ConfirmationRequired {
                    from,
                    candidate: candidate.id,
                }
            }
            (_, None) => {
                self.notice = Some(FailoverNotice {
                    kind: "offline".into(),
                    from: from.clone(),
                    to: None,
                    message: "Ни один API-узел не отвечает. Показаны сохранённые данные.".into(),
                    mention_pending_operation: self.pending_operation_id.is_some(),
                });
                FailoverEvent::Offline { from }
            }
        }
    }

    /// Confirm a proposed switch. Used by the «С подтверждением» mode and by
    /// manual recovery of a pinned node.
    pub fn confirm_switch(&mut self, candidate: &str, now: u64) -> Result<FailoverEvent, String> {
        let Some(node) = self.node(candidate) else {
            return Err("кандидат не найден".into());
        };
        if !node.online || !node.trusted {
            return Err("резервный узел недоступен или не доверен".into());
        }
        if self.current == candidate {
            return Ok(FailoverEvent::NoChange);
        }
        let from = self.current.clone();
        let was_pinned = self.pinned.as_deref() == Some(from.as_str());
        self.apply_switch(&from, candidate, "confirm", now, "confirmed_switched");
        if was_pinned {
            self.pinned = Some(candidate.to_string());
        }
        Ok(FailoverEvent::Switched {
            from,
            to: candidate.to_string(),
            reason: "confirm".into(),
        })
    }

    /// Manually select a reachable node; this choice is pinned and persisted
    /// as the operator's explicit choice.
    pub fn select_manual(&mut self, node_id: &str, now: u64) -> Result<(), String> {
        let Some(node) = self.node(node_id) else {
            return Err("узел не найден".into());
        };
        if !node.online || !node.trusted {
            return Err("узел недоступен или не доверен".into());
        }
        let from = self.current.clone();
        self.current = node_id.to_string();
        self.pinned = Some(node_id.to_string());
        self.notice = None;
        self.reauth_required = false;
        if from != node_id {
            self.switch_log.push(SwitchRecord {
                from,
                to: node_id.to_string(),
                reason: "manual".into(),
                at: now,
            });
        }
        Ok(())
    }

    /// Clear manual pinning and select the lowest-RTT trusted online node.
    pub fn choose_auto(&mut self, now: u64) -> Result<(), String> {
        let Some(best) = self
            .nodes
            .iter()
            .filter(|n| n.online && n.trusted)
            .min_by_key(|n| (n.rtt_ms, n.id.clone()))
            .cloned()
        else {
            return Err("нет доступных API-узлов".into());
        };
        self.pinned = None;
        if self.current != best.id {
            let from = self.current.clone();
            self.current = best.id.clone();
            self.switch_log.push(SwitchRecord {
                from,
                to: best.id,
                reason: "manual".into(),
                at: now,
            });
        }
        self.notice = None;
        Ok(())
    }

    pub fn clear_pin(&mut self) {
        self.pinned = None;
    }

    pub fn set_mode(&mut self, mode: FailoverMode) {
        self.mode = mode;
    }

    /// Record a restored node. Sticky policy: never switch back automatically.
    pub fn on_restore(&mut self, node_id: &str) -> FailoverEvent {
        let current = self.current.clone();
        let Some(node) = self.node_mut(node_id) else {
            return FailoverEvent::NoChange;
        };
        if node.online {
            return FailoverEvent::NoChange;
        }
        node.online = true;
        if self.notice.is_some() && node_id != current {
            if let Some(notice) = self.notice.as_mut() {
                notice.message = format!(
                    "{} снова доступен. Автоматический возврат не выполняется.",
                    label_of(&self.nodes, node_id)
                );
            }
        }
        FailoverEvent::NodeRestored {
            node: node_id.to_string(),
            can_return: node_id != current,
        }
    }

    /// Manual return after a previous failure. It is a manual selection and
    /// therefore pins the chosen node.
    pub fn return_to(&mut self, node_id: &str, now: u64) -> Result<(), String> {
        self.select_manual(node_id, now)
    }

    /// Mark that the new node requires re-authentication; pending operation ID
    /// is preserved.
    pub fn require_reauth(&mut self) {
        self.reauth_required = true;
    }

    fn apply_switch(&mut self, from: &str, to: &str, reason: &str, now: u64, notice_kind: &str) {
        self.current = to.to_string();
        self.switch_log.push(SwitchRecord {
            from: from.to_string(),
            to: to.to_string(),
            reason: reason.to_string(),
            at: now,
        });
        let mention = self.pending_operation_id.is_some();
        let message = match notice_kind {
            "auto_switched" => "Автоматическое переключение API-узла. VPN-подключения и маршруты Entry → Exit не изменились.".to_string(),
            _ => "Переключение подтверждено вручную. VPN-подключения и маршруты Entry → Exit не изменились.".to_string(),
        };
        self.notice = Some(FailoverNotice {
            kind: notice_kind.to_string(),
            from: from.to_string(),
            to: Some(to.to_string()),
            message,
            mention_pending_operation: mention,
        });
    }
}

fn label_of(nodes: &[ApiNode], id: &str) -> String {
    nodes
        .iter()
        .find(|n| n.id == id)
        .map(|n| n.label.clone())
        .unwrap_or_else(|| id.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn nodes() -> Vec<ApiNode> {
        vec![
            ApiNode {
                id: "a".into(),
                label: "Узел A".into(),
                rtt_ms: 24,
                online: true,
                trusted: true,
            },
            ApiNode {
                id: "b".into(),
                label: "Узел B".into(),
                rtt_ms: 38,
                online: true,
                trusted: true,
            },
            ApiNode {
                id: "c".into(),
                label: "Узел C".into(),
                rtt_ms: 61,
                online: true,
                trusted: true,
            },
        ]
    }

    #[test]
    fn auto_switches_to_best_backup_keeps_operation_and_never_auto_returns() {
        let mut f = ApiFailover::new(nodes(), "a", FailoverMode::Auto);
        f.pending_operation_id = Some("op-7f3a2c".into());
        let event = f.on_failure("a", 1000);
        assert_eq!(
            event,
            FailoverEvent::Switched {
                from: "a".into(),
                to: "b".into(),
                reason: "auto".into()
            }
        );
        assert_eq!(f.current, "b");
        assert_eq!(f.pending_operation_id.as_deref(), Some("op-7f3a2c"));
        assert!(f.notice.as_ref().unwrap().mention_pending_operation);
        assert!(!f.notice.as_ref().unwrap().message.is_empty());

        let restore = f.on_restore("a");
        assert_eq!(
            restore,
            FailoverEvent::NodeRestored {
                node: "a".into(),
                can_return: true
            }
        );
        assert_eq!(
            f.current, "b",
            "sticky: no automatic return to restored node"
        );
        assert_eq!(f.switch_log.len(), 1);

        f.return_to("a", 2000).unwrap();
        assert_eq!(f.current, "a");
        assert_eq!(f.pinned.as_deref(), Some("a"));
    }

    #[test]
    fn confirm_mode_requires_confirmation_and_cancel_keeps_state() {
        let mut f = ApiFailover::new(nodes(), "a", FailoverMode::Confirm);
        assert_eq!(
            f.on_failure("a", 1000),
            FailoverEvent::ConfirmationRequired {
                from: "a".into(),
                candidate: "b".into()
            }
        );
        assert_eq!(f.current, "a");
        assert!(!f.is_connected());
        let switched = f.confirm_switch("b", 1100).unwrap();
        assert_eq!(
            switched,
            FailoverEvent::Switched {
                from: "a".into(),
                to: "b".into(),
                reason: "confirm".into()
            }
        );
        assert_eq!(f.current, "b");
        assert!(f.notice.as_ref().unwrap().kind == "confirmed_switched");
    }

    #[test]
    fn pinned_node_blocks_auto_failover_until_manual_confirmation() {
        let mut f = ApiFailover::new(nodes(), "a", FailoverMode::Auto);
        f.pinned = Some("a".into());
        assert_eq!(
            f.on_failure("a", 1000),
            FailoverEvent::PinnedBlocked {
                from: "a".into(),
                candidate: Some("b".into())
            }
        );
        assert_eq!(f.current, "a");
        assert_eq!(f.notice.as_ref().unwrap().kind, "pinned_blocked");
        f.confirm_switch("b", 1100).unwrap();
        assert_eq!(f.current, "b");
        assert_eq!(
            f.pinned.as_deref(),
            Some("b"),
            "confirmed manual switch promotes the pin to the new node"
        );
    }

    #[test]
    fn all_nodes_offline_and_trusted_filter() {
        let mut list = nodes();
        list[1].trusted = false;
        list[2].trusted = false;
        let mut f = ApiFailover::new(list, "a", FailoverMode::Auto);
        f.on_failure("a", 1);
        // B and C are online but not trusted; no trusted backup remains.
        assert_eq!(f.notice.as_ref().unwrap().kind, "offline");
        assert_eq!(f.current, "a");
    }

    #[test]
    fn failure_of_other_node_does_not_switch() {
        let mut f = ApiFailover::new(nodes(), "a", FailoverMode::Auto);
        assert_eq!(
            f.on_failure("c", 1),
            FailoverEvent::OtherNodeUnavailable { node: "c".into() }
        );
        assert_eq!(f.current, "a");
        assert!(f.notice.is_none());
    }
}
