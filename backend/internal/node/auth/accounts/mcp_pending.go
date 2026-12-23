package accounts

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// MCPPendingActionTTL is the default lifetime of a prepared MCP write action
// awaiting Telegram confirmation.
const MCPPendingActionTTL = 10 * time.Minute

const (
	MCPPendingStatusPending   = "pending"
	MCPPendingStatusExecuting = "executing"
	MCPPendingStatusApplied   = "applied"
	MCPPendingStatusAccepted  = "accepted"
	MCPPendingStatusRejected  = "rejected"
	MCPPendingStatusFailed    = "failed"
	MCPPendingStatusExpired   = "expired"
)

var (
	ErrMCPActionNotFound        = errors.New("mcp pending action not found")
	ErrMCPActionConflict        = errors.New("mcp pending action conflict")
	ErrMCPActionExpired         = errors.New("mcp pending action expired")
	ErrMCPActionForbidden       = errors.New("mcp pending action forbidden")
	ErrMCPActionInvalidDecision = errors.New("invalid mcp pending decision")
)

// MCPPendingAction is the durable prepared write action. ParamsJSON contains
// only validated non-secret tool parameters; raw MCP tokens, hashes and
// business secrets are never stored here.
type MCPPendingAction struct {
	ID             string
	ActorID        string
	TokenID        string
	OperationID    string
	Tool           string
	TargetID       string
	ParamsJSON     string
	ParamsDigest   string
	Summary        string
	Status         string
	CreatedAt      int64
	ExpiresAt      int64
	NotifiedAt     int64
	DecidedAt      int64
	DecidedBy      string
	ResultJSON     string
	TelegramUserID int64
}

// MCPPendingConfirmation is the safe projection polled by the Telegram bot.
// It never includes token ids, params or result internals.
type MCPPendingConfirmation struct {
	ID             string
	ActorID        string
	TelegramUserID int64
	Tool           string
	Summary        string
	ExpiresAt      int64
	CreatedAt      int64
}

// CreateMCPPendingActionInput is the validated input for a prepared action.
type CreateMCPPendingActionInput struct {
	ActorID      string
	TokenID      string
	OperationID  string
	Tool         string
	TargetID     string
	Params       []byte
	ParamsDigest string
	Summary      string
	TTL          time.Duration
	Now          time.Time
}

func (s *Store) auditMCPAction(ctx context.Context, actorID, action, outcome, detail string) {
	if len(detail) > 512 {
		detail = detail[:512]
	}
	_ = s.RecordAudit(ctx, AuditEvent{ActorID: actorID, Action: action, Outcome: outcome, Detail: detail})
}

func validMCPDigest(digest string) bool {
	if len(digest) != 64 || digest != strings.ToLower(digest) {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func validMCPActionField(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, c := range value {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == ':' || c == '@') {
			return false
		}
	}
	return true
}

func validMCPActionID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, c := range value {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

const mcpPendingColumns = `p.action_id,p.actor_id,p.token_id,p.operation_id,p.tool,p.target_id,p.params_json,p.params_digest,p.summary,
	p.status,p.created_at,p.expires_at,p.notified_at,p.decided_at,p.decided_by,p.result_json,COALESCE(a.telegram_user_id,0)`

func scanMCPPendingAction(row rowScanner) (MCPPendingAction, error) {
	var a MCPPendingAction
	err := row.Scan(&a.ID, &a.ActorID, &a.TokenID, &a.OperationID, &a.Tool, &a.TargetID,
		&a.ParamsJSON, &a.ParamsDigest, &a.Summary, &a.Status, &a.CreatedAt, &a.ExpiresAt,
		&a.NotifiedAt, &a.DecidedAt, &a.DecidedBy, &a.ResultJSON, &a.TelegramUserID)
	if err != nil {
		return MCPPendingAction{}, err
	}
	return a, nil
}

// CreateMCPPendingAction stores a validated prepared write action. It is
// idempotent by (actor_id, operation_id): the same canonical digest returns
// the existing action (pending or terminal), while a different digest fails
// with ErrMCPActionConflict without changing state.
func (s *Store) CreateMCPPendingAction(ctx context.Context, in CreateMCPPendingActionInput) (MCPPendingAction, error) {
	now := mcpNow(in.Now)
	ttl := in.TTL
	if ttl <= 0 {
		ttl = MCPPendingActionTTL
	}
	valid := validMCPActionField(in.ActorID) && validMCPActionField(in.TokenID) &&
		validMCPActionField(in.OperationID) && validMCPActionField(in.Tool) &&
		(in.TargetID == "" || validMCPActionField(in.TargetID)) &&
		validMCPDigest(in.ParamsDigest) && ttl >= time.Second && ttl <= 24*time.Hour
	params := bytes.TrimSpace(in.Params)
	if len(params) == 0 || len(params) > 65536 || params[0] != '{' || !json.Valid(params) {
		valid = false
	}
	summary := strings.TrimSpace(in.Summary)
	if summary == "" || len(summary) > 512 || containsControl(summary) {
		valid = false
	}
	if !valid {
		s.auditMCPAction(ctx, in.ActorID, "mcp_action_prepare", "Denied", "invalid_request")
		return MCPPendingAction{}, ErrInvalid
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MCPPendingAction{}, err
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM auth_accounts WHERE actor_id=?`, in.ActorID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		s.auditMCPAction(ctx, in.ActorID, "mcp_action_prepare", "Denied", "account_not_found")
		return MCPPendingAction{}, ErrNotFound
	} else if err != nil {
		return MCPPendingAction{}, err
	}

	existing, err := scanMCPPendingAction(tx.QueryRowContext(ctx, `SELECT `+mcpPendingColumns+`
		FROM auth_mcp_pending p LEFT JOIN auth_accounts a ON a.actor_id=p.actor_id
		WHERE p.actor_id=? AND p.operation_id=?`, in.ActorID, in.OperationID))
	if err == nil {
		_ = tx.Rollback()
		if existing.ParamsDigest != in.ParamsDigest {
			s.auditMCPAction(ctx, in.ActorID, "mcp_action_prepare", "Denied", "action_id="+existing.ID+" operation_id="+in.OperationID+" tool="+in.Tool+" reason=conflict")
			return MCPPendingAction{}, ErrMCPActionConflict
		}
		s.auditMCPAction(ctx, in.ActorID, "mcp_action_prepare", "Allowed", "action_id="+existing.ID+" operation_id="+existing.OperationID+" tool="+existing.Tool+" idempotent=true")
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return MCPPendingAction{}, err
	}

	actionID := "mcpact-" + rand.Text()
	action := MCPPendingAction{
		ID: actionID, ActorID: in.ActorID, TokenID: in.TokenID, OperationID: in.OperationID,
		Tool: in.Tool, TargetID: in.TargetID, ParamsJSON: string(params), ParamsDigest: in.ParamsDigest,
		Summary: summary, Status: MCPPendingStatusPending, CreatedAt: now.Unix(),
		ExpiresAt: now.Add(ttl).Unix(),
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO auth_mcp_pending(action_id,actor_id,token_id,operation_id,tool,target_id,params_json,params_digest,summary,status,created_at,expires_at,notified_at,decided_at,decided_by,result_json)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,0,0,'','')`,
		action.ID, action.ActorID, action.TokenID, action.OperationID, action.Tool, action.TargetID,
		action.ParamsJSON, action.ParamsDigest, action.Summary, action.Status, action.CreatedAt, action.ExpiresAt); err != nil {
		if isUnique(err) {
			// A concurrent prepare with the same operation_id won the race.
			_ = tx.Rollback()
			existing, qerr := s.findMCPPendingByOperation(ctx, in.ActorID, in.OperationID)
			if qerr == nil {
				if existing.ParamsDigest != in.ParamsDigest {
					s.auditMCPAction(ctx, in.ActorID, "mcp_action_prepare", "Denied", "operation_id="+in.OperationID+" tool="+in.Tool+" reason=conflict")
					return MCPPendingAction{}, ErrMCPActionConflict
				}
				s.auditMCPAction(ctx, in.ActorID, "mcp_action_prepare", "Allowed", "action_id="+existing.ID+" operation_id="+existing.OperationID+" tool="+existing.Tool+" idempotent=true")
				return existing, nil
			}
		}
		return MCPPendingAction{}, err
	}
	if err := tx.Commit(); err != nil {
		return MCPPendingAction{}, err
	}
	s.auditMCPAction(ctx, in.ActorID, "mcp_action_prepare", "Allowed", "action_id="+action.ID+" operation_id="+action.OperationID+" tool="+action.Tool)
	return action, nil
}

// findMCPPendingByOperation looks up an action by its idempotency key.
func (s *Store) findMCPPendingByOperation(ctx context.Context, actorID, operationID string) (MCPPendingAction, error) {
	a, err := scanMCPPendingAction(s.db.QueryRowContext(ctx, `SELECT `+mcpPendingColumns+`
		FROM auth_mcp_pending p LEFT JOIN auth_accounts a ON a.actor_id=p.actor_id
		WHERE p.actor_id=? AND p.operation_id=?`, actorID, operationID))
	if errors.Is(err, sql.ErrNoRows) {
		return MCPPendingAction{}, ErrMCPActionNotFound
	}
	if err != nil {
		return MCPPendingAction{}, err
	}
	return a, nil
}

// GetMCPPendingAction returns one pending action by id, including the bound
// account Telegram user id for actor binding checks.
func (s *Store) GetMCPPendingAction(ctx context.Context, actionID string) (MCPPendingAction, error) {
	if !validMCPActionID(actionID) {
		return MCPPendingAction{}, ErrInvalid
	}
	a, err := scanMCPPendingAction(s.db.QueryRowContext(ctx, `SELECT `+mcpPendingColumns+`
		FROM auth_mcp_pending p LEFT JOIN auth_accounts a ON a.actor_id=p.actor_id WHERE p.action_id=?`, actionID))
	if errors.Is(err, sql.ErrNoRows) {
		return MCPPendingAction{}, ErrMCPActionNotFound
	}
	if err != nil {
		return MCPPendingAction{}, err
	}
	return a, nil
}

// ListMCPPendingConfirmations lazily expires stale pending actions and returns
// unexpired, unnotified pending actions of active bound accounts in creation
// order. Unbound accounts are skipped.
func (s *Store) ListMCPPendingConfirmations(ctx context.Context, now time.Time, limit int) ([]MCPPendingConfirmation, error) {
	if limit < 1 || limit > 100 {
		return nil, ErrInvalid
	}
	now = mcpNow(now)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE auth_mcp_pending SET status=? WHERE status=? AND expires_at<=?`,
		MCPPendingStatusExpired, MCPPendingStatusPending, now.Unix()); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.action_id,p.actor_id,COALESCE(a.telegram_user_id,0),p.tool,p.summary,p.expires_at,p.created_at
		FROM auth_mcp_pending p JOIN auth_accounts a ON a.actor_id=p.actor_id
		WHERE p.status=? AND p.notified_at=0 AND p.expires_at>? AND a.status=? AND a.telegram_user_id IS NOT NULL AND a.telegram_user_id>0
		ORDER BY p.created_at,p.action_id LIMIT ?`, MCPPendingStatusPending, now.Unix(), StatusActive, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPPendingConfirmation{}
	for rows.Next() {
		var item MCPPendingConfirmation
		if err := rows.Scan(&item.ID, &item.ActorID, &item.TelegramUserID, &item.Tool, &item.Summary, &item.ExpiresAt, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// MarkMCPPendingNotified records that the bot delivered the confirmation
// prompt. Repeating the call for an already notified pending action is
// idempotent.
func (s *Store) MarkMCPPendingNotified(ctx context.Context, actionID string, now time.Time) error {
	if !validMCPActionID(actionID) {
		return ErrInvalid
	}
	now = mcpNow(now)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	var expiresAt, notifiedAt int64
	err = tx.QueryRowContext(ctx, `SELECT status,expires_at,notified_at FROM auth_mcp_pending WHERE action_id=?`, actionID).Scan(&status, &expiresAt, &notifiedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMCPActionNotFound
	}
	if err != nil {
		return err
	}
	if status != MCPPendingStatusPending {
		if status == MCPPendingStatusExpired {
			return ErrMCPActionExpired
		}
		return ErrMCPActionConflict
	}
	if expiresAt <= now.Unix() {
		if _, err := tx.ExecContext(ctx, `UPDATE auth_mcp_pending SET status=? WHERE action_id=? AND status=?`,
			MCPPendingStatusExpired, actionID, MCPPendingStatusPending); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		return ErrMCPActionExpired
	}
	if notifiedAt != 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE auth_mcp_pending SET notified_at=? WHERE action_id=? AND status=? AND notified_at=0`,
		now.Unix(), actionID, MCPPendingStatusPending); err != nil {
		return err
	}
	return tx.Commit()
}

// DecideMCPPendingAction atomically claims a pending action for a Telegram
// confirmation decision. Only the account bound to telegramUserID may decide.
// Reject closes the action without executing it; approve moves it to
// executing so the caller can perform the domain mutation exactly once and
// then call FinishMCPPendingAction. Terminal repeats with the same decision
// return the stored result idempotently; opposite decisions fail with
// ErrMCPActionConflict.
func (s *Store) DecideMCPPendingAction(ctx context.Context, actionID, decision string, telegramUserID int64, now time.Time) (MCPPendingAction, error) {
	if !validMCPActionID(actionID) || telegramUserID <= 0 || (decision != "approve" && decision != "reject") {
		return MCPPendingAction{}, ErrMCPActionInvalidDecision
	}
	now = mcpNow(now)
	decidedBy := "telegram:" + fmt.Sprintf("%d", telegramUserID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MCPPendingAction{}, err
	}
	defer tx.Rollback()

	action, err := scanMCPPendingAction(tx.QueryRowContext(ctx, `SELECT `+mcpPendingColumns+`
		FROM auth_mcp_pending p LEFT JOIN auth_accounts a ON a.actor_id=p.actor_id
		WHERE p.action_id=?`, actionID))
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		s.auditMCPAction(ctx, "", "mcp_action_confirm", "Denied", "action_id="+actionID+" reason=not_found")
		return MCPPendingAction{}, ErrMCPActionNotFound
	}
	if err != nil {
		return MCPPendingAction{}, err
	}
	auditDetail := "action_id=" + action.ID + " operation_id=" + action.OperationID + " tool=" + action.Tool
	switch action.Status {
	case MCPPendingStatusPending:
		if action.ExpiresAt <= now.Unix() {
			if _, err := tx.ExecContext(ctx, `UPDATE auth_mcp_pending SET status=? WHERE action_id=? AND status=?`,
				MCPPendingStatusExpired, action.ID, MCPPendingStatusPending); err != nil {
				return MCPPendingAction{}, err
			}
			if err := tx.Commit(); err != nil {
				return MCPPendingAction{}, err
			}
			s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Denied", auditDetail+" decision="+decision+" reason=expired")
			return MCPPendingAction{}, ErrMCPActionExpired
		}
		if action.TelegramUserID <= 0 || action.TelegramUserID != telegramUserID {
			_ = tx.Rollback()
			s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Denied", auditDetail+" decision="+decision+" reason=telegram_mismatch")
			return MCPPendingAction{}, ErrMCPActionForbidden
		}
		if decision == "reject" {
			result, _ := json.Marshal(map[string]string{"operation_id": action.OperationID, "status": "Rejected"})
			if _, err := tx.ExecContext(ctx, `UPDATE auth_mcp_pending SET status=?,decided_at=?,decided_by=?,result_json=? WHERE action_id=? AND status=?`,
				MCPPendingStatusRejected, now.Unix(), decidedBy, string(result), action.ID, MCPPendingStatusPending); err != nil {
				return MCPPendingAction{}, err
			}
			if err := tx.Commit(); err != nil {
				return MCPPendingAction{}, err
			}
			action.Status = MCPPendingStatusRejected
			action.DecidedAt = now.Unix()
			action.DecidedBy = decidedBy
			action.ResultJSON = string(result)
			s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Allowed", auditDetail+" decision=reject status=rejected")
			return action, nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE auth_mcp_pending SET status=?,decided_at=?,decided_by=? WHERE action_id=? AND status=?`,
			MCPPendingStatusExecuting, now.Unix(), decidedBy, action.ID, MCPPendingStatusPending); err != nil {
			return MCPPendingAction{}, err
		}
		if err := tx.Commit(); err != nil {
			return MCPPendingAction{}, err
		}
		action.Status = MCPPendingStatusExecuting
		action.DecidedAt = now.Unix()
		action.DecidedBy = decidedBy
		s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Allowed", auditDetail+" decision=approve status=executing")
		return action, nil
	case MCPPendingStatusExecuting:
		_ = tx.Rollback()
		s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Denied", auditDetail+" decision="+decision+" reason=in_progress")
		return MCPPendingAction{}, ErrMCPActionConflict
	case MCPPendingStatusExpired:
		_ = tx.Rollback()
		s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Denied", auditDetail+" decision="+decision+" reason=expired")
		return MCPPendingAction{}, ErrMCPActionExpired
	case MCPPendingStatusRejected, MCPPendingStatusApplied, MCPPendingStatusAccepted, MCPPendingStatusFailed:
		if action.TelegramUserID <= 0 || action.TelegramUserID != telegramUserID {
			_ = tx.Rollback()
			s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Denied", auditDetail+" decision="+decision+" reason=telegram_mismatch")
			return MCPPendingAction{}, ErrMCPActionForbidden
		}
		_ = tx.Rollback()
		if action.Status == MCPPendingStatusRejected {
			if decision == "reject" {
				s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Allowed", auditDetail+" decision=reject status=rejected idempotent=true")
				return action, nil
			}
			s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Denied", auditDetail+" decision=approve reason=already_rejected")
			return MCPPendingAction{}, ErrMCPActionConflict
		}
		if decision == "approve" {
			s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Allowed", auditDetail+" decision=approve status="+action.Status+" idempotent=true")
			return action, nil
		}
		s.auditMCPAction(ctx, action.ActorID, "mcp_action_confirm", "Denied", auditDetail+" decision=reject status="+action.Status+" reason=already_decided")
		return MCPPendingAction{}, ErrMCPActionConflict
	default:
		_ = tx.Rollback()
		return MCPPendingAction{}, ErrInvalid
	}
}

// FinishMCPPendingAction records the safe execution result of a claimed
// action. Only executing actions transition; terminal statuses are one of
// applied, accepted or failed.
func (s *Store) FinishMCPPendingAction(ctx context.Context, actionID, status string, resultJSON []byte, now time.Time) (MCPPendingAction, error) {
	if !validMCPActionID(actionID) {
		return MCPPendingAction{}, ErrInvalid
	}
	switch status {
	case MCPPendingStatusApplied, MCPPendingStatusAccepted, MCPPendingStatusFailed:
	default:
		return MCPPendingAction{}, ErrInvalid
	}
	result := bytes.TrimSpace(resultJSON)
	if len(result) == 0 {
		result = []byte("{}")
	}
	if len(result) > 65536 || result[0] != '{' || !json.Valid(result) {
		return MCPPendingAction{}, ErrInvalid
	}
	now = mcpNow(now)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MCPPendingAction{}, err
	}
	defer tx.Rollback()
	action, err := scanMCPPendingAction(tx.QueryRowContext(ctx, `SELECT `+mcpPendingColumns+`
		FROM auth_mcp_pending p LEFT JOIN auth_accounts a ON a.actor_id=p.actor_id WHERE p.action_id=?`, actionID))
	if errors.Is(err, sql.ErrNoRows) {
		return MCPPendingAction{}, ErrMCPActionNotFound
	}
	if err != nil {
		return MCPPendingAction{}, err
	}
	if action.Status != MCPPendingStatusExecuting {
		if action.Status == status {
			_ = tx.Rollback()
			return action, nil
		}
		return MCPPendingAction{}, ErrMCPActionConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE auth_mcp_pending SET status=?,result_json=? WHERE action_id=? AND status=?`,
		status, string(result), actionID, MCPPendingStatusExecuting); err != nil {
		return MCPPendingAction{}, err
	}
	if err := tx.Commit(); err != nil {
		return MCPPendingAction{}, err
	}
	action.Status = status
	action.ResultJSON = string(result)
	outcome := "Allowed"
	if status == MCPPendingStatusFailed {
		outcome = "Denied"
	}
	s.auditMCPAction(ctx, action.ActorID, "mcp_action_result", outcome,
		"action_id="+action.ID+" operation_id="+action.OperationID+" tool="+action.Tool+" status="+status)
	return action, nil
}
