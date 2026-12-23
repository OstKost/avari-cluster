package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
)

var (
	ErrMCPTelegramRequired  = errors.New("telegram binding required for mcp token")
	ErrMCPTokenNotFound     = errors.New("mcp token not found")
	ErrMCPTokenInvalid      = errors.New("mcp token invalid")
	ErrMCPTokenExpired      = errors.New("mcp token expired")
	ErrMCPTokenRevoked      = errors.New("mcp token revoked")
	ErrMCPTokenInactive     = errors.New("mcp token account inactive")
	ErrMCPTokenRoleMismatch = errors.New("mcp token role mismatch")
	ErrMCPTokenNameInvalid  = errors.New("invalid mcp token name")
)

// MCPToken is the metadata of a scoped bearer token. Raw token values and
// their hashes are never part of this projection.
type MCPToken struct {
	ID         string
	ActorID    string
	Name       string
	Scopes     []string
	CreatedAt  int64
	ExpiresAt  int64
	RevokedAt  int64
	LastUsedAt int64
}

// Active reports whether the token is not revoked, not expired and still
// carries scopes valid for the account's current role.
func (t MCPToken) Active(now time.Time, role string) bool {
	if t.RevokedAt != 0 || t.ExpiresAt <= now.Unix() {
		return false
	}
	if _, err := mcpaccess.ValidateScopes(role, t.Scopes); err != nil {
		return false
	}
	return true
}

// IssuedMCPToken carries the single raw token presentation. The raw value is
// returned only from IssueMCPToken and is never persisted.
type IssuedMCPToken struct {
	Token  string
	Record MCPToken
}

const mcpTokenColumns = `token_id,actor_id,name,scopes,created_at,expires_at,revoked_at,last_used_at`

func scanMCPTokenRow(row rowScanner) (MCPToken, error) {
	var t MCPToken
	var rawScopes string
	if err := row.Scan(&t.ID, &t.ActorID, &t.Name, &rawScopes, &t.CreatedAt, &t.ExpiresAt, &t.RevokedAt, &t.LastUsedAt); err != nil {
		return MCPToken{}, err
	}
	if err := json.Unmarshal([]byte(rawScopes), &t.Scopes); err != nil {
		return MCPToken{}, fmt.Errorf("decode mcp token scopes: %w", err)
	}
	if t.Scopes == nil {
		t.Scopes = []string{}
	}
	return t, nil
}

func mcpNow(now time.Time) time.Time {
	if now.IsZero() {
		return time.Now().UTC()
	}
	return now.UTC()
}

func validMCPTokenName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 || containsControl(name) {
		return "", false
	}
	return name, true
}

func (s *Store) auditMCPToken(ctx context.Context, actorID, action, outcome, detail string) {
	_ = s.RecordAudit(ctx, AuditEvent{ActorID: actorID, Action: action, Outcome: outcome, Detail: detail})
}

// IssueMCPToken creates a scoped bearer token for an active account with a
// bound Telegram identity. Only the SHA-256 hash of the raw token is stored;
// the raw value is returned once. Audit events never contain the raw value or
// its hash.
func (s *Store) IssueMCPToken(ctx context.Context, actorID, name string, scopes []string, ttl time.Duration, now time.Time) (IssuedMCPToken, error) {
	if actorID == "" || len(actorID) > 128 {
		return IssuedMCPToken{}, ErrInvalid
	}
	now = mcpNow(now)
	if ttl <= 0 || ttl > 365*24*time.Hour {
		s.auditMCPToken(ctx, actorID, "mcp_token_issue", "Denied", "invalid_ttl")
		return IssuedMCPToken{}, ErrInvalid
	}
	name, ok := validMCPTokenName(name)
	if !ok {
		s.auditMCPToken(ctx, actorID, "mcp_token_issue", "Denied", "invalid_name")
		return IssuedMCPToken{}, ErrMCPTokenNameInvalid
	}
	acc, err := s.FindByActor(ctx, actorID)
	if errors.Is(err, ErrNotFound) {
		s.auditMCPToken(ctx, actorID, "mcp_token_issue", "Denied", "account_not_found")
		return IssuedMCPToken{}, ErrNotFound
	}
	if err != nil {
		return IssuedMCPToken{}, err
	}
	if acc.Status != StatusActive {
		s.auditMCPToken(ctx, actorID, "mcp_token_issue", "Denied", "account_inactive")
		return IssuedMCPToken{}, ErrInactive
	}
	if acc.TelegramUserID <= 0 {
		s.auditMCPToken(ctx, actorID, "mcp_token_issue", "Denied", "telegram_required")
		return IssuedMCPToken{}, ErrMCPTelegramRequired
	}
	normalized, err := mcpaccess.ValidateScopes(acc.Role, scopes)
	if err != nil {
		s.auditMCPToken(ctx, actorID, "mcp_token_issue", "Denied", "invalid_scopes")
		return IssuedMCPToken{}, err
	}
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return IssuedMCPToken{}, fmt.Errorf("generate mcp token: %w", err)
	}
	raw := base64.RawURLEncoding.EncodeToString(rawBytes)
	sum := sha256.Sum256([]byte(raw))
	tokenHash := hex.EncodeToString(sum[:])
	tokenID := "mcp-" + rand.Text()
	createdAt := now.Unix()
	expiresAt := now.Add(ttl).Unix()
	scopesJSON, err := json.Marshal(normalized)
	if err != nil {
		return IssuedMCPToken{}, err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO auth_mcp_tokens(token_id,actor_id,token_hash,name,scopes,created_at,expires_at,revoked_at,last_used_at)
		VALUES(?,?,?,?,?,?,?,0,0)`, tokenID, actorID, tokenHash, name, string(scopesJSON), createdAt, expiresAt); err != nil {
		return IssuedMCPToken{}, err
	}
	s.auditMCPToken(ctx, actorID, "mcp_token_issue", "Allowed", "token_id="+tokenID)
	return IssuedMCPToken{
		Token: raw,
		Record: MCPToken{
			ID: tokenID, ActorID: actorID, Name: name, Scopes: normalized,
			CreatedAt: createdAt, ExpiresAt: expiresAt,
		},
	}, nil
}

// ListMCPTokens returns only metadata of the actor's own tokens, newest first.
// Raw token values and hashes are never selected.
func (s *Store) ListMCPTokens(ctx context.Context, actorID string) ([]MCPToken, error) {
	if actorID == "" || len(actorID) > 128 {
		return nil, ErrInvalid
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+mcpTokenColumns+`
		FROM auth_mcp_tokens WHERE actor_id=? ORDER BY created_at DESC, token_id`, actorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPToken{}
	for rows.Next() {
		t, err := scanMCPTokenRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeMCPToken revokes one of the actor's own tokens. Unknown and foreign
// token IDs have the same not-found result. Repeating the revoke is
// idempotent and keeps the original revoked_at timestamp.
func (s *Store) RevokeMCPToken(ctx context.Context, actorID, tokenID string, now time.Time) error {
	if actorID == "" || len(actorID) > 128 || tokenID == "" || len(tokenID) > 128 {
		return ErrInvalid
	}
	now = mcpNow(now)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var revokedAt int64
	err = tx.QueryRowContext(ctx, `SELECT revoked_at FROM auth_mcp_tokens WHERE token_id=? AND actor_id=?`, tokenID, actorID).Scan(&revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		s.auditMCPToken(ctx, actorID, "mcp_token_revoke", "Denied", "not_found")
		return ErrMCPTokenNotFound
	}
	if err != nil {
		return err
	}
	if revokedAt == 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE auth_mcp_tokens SET revoked_at=? WHERE token_id=? AND actor_id=? AND revoked_at=0`,
			now.Unix(), tokenID, actorID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.auditMCPToken(ctx, actorID, "mcp_token_revoke", "Allowed", "token_id="+tokenID)
	return nil
}

func (s *Store) findMCPTokenByHash(ctx context.Context, tokenHash string) (MCPToken, error) {
	t, err := scanMCPTokenRow(s.db.QueryRowContext(ctx, `SELECT `+mcpTokenColumns+`
		FROM auth_mcp_tokens WHERE token_hash=?`, tokenHash))
	if errors.Is(err, sql.ErrNoRows) {
		return MCPToken{}, ErrMCPTokenInvalid
	}
	if err != nil {
		return MCPToken{}, err
	}
	return t, nil
}

func (s *Store) findMCPTokenByID(ctx context.Context, actorID, tokenID string) (MCPToken, error) {
	t, err := scanMCPTokenRow(s.db.QueryRowContext(ctx, `SELECT `+mcpTokenColumns+`
		FROM auth_mcp_tokens WHERE token_id=? AND actor_id=?`, tokenID, actorID))
	if errors.Is(err, sql.ErrNoRows) {
		return MCPToken{}, ErrMCPTokenNotFound
	}
	if err != nil {
		return MCPToken{}, err
	}
	return t, nil
}

// validateMCPTokenForAccount checks revocation, expiry, account activity,
// Telegram binding and current role compatibility. It returns the account and
// token when every invariant holds.
func (s *Store) validateMCPTokenForAccount(ctx context.Context, t MCPToken, now time.Time) (Account, error) {
	if t.RevokedAt != 0 {
		return Account{}, ErrMCPTokenRevoked
	}
	if t.ExpiresAt <= now.Unix() {
		return Account{}, ErrMCPTokenExpired
	}
	acc, err := s.FindByActor(ctx, t.ActorID)
	if errors.Is(err, ErrNotFound) {
		return Account{}, ErrMCPTokenInvalid
	}
	if err != nil {
		return Account{}, err
	}
	if acc.Status != StatusActive {
		return Account{}, ErrMCPTokenInactive
	}
	if acc.TelegramUserID <= 0 {
		return Account{}, ErrMCPTelegramRequired
	}
	if _, err := mcpaccess.ValidateScopes(acc.Role, t.Scopes); err != nil {
		return Account{}, ErrMCPTokenRoleMismatch
	}
	return acc, nil
}

// AuthenticateMCPToken resolves a raw bearer token by SHA-256 hash. Revoked,
// expired, inactive, unbound, role-incompatible or unknown tokens fail closed.
// A successful authentication updates last_used_at.
func (s *Store) AuthenticateMCPToken(ctx context.Context, raw string, now time.Time) (Account, MCPToken, error) {
	if raw == "" || len(raw) > 512 {
		return Account{}, MCPToken{}, ErrMCPTokenInvalid
	}
	now = mcpNow(now)
	sum := sha256.Sum256([]byte(raw))
	t, err := s.findMCPTokenByHash(ctx, hex.EncodeToString(sum[:]))
	if err != nil {
		return Account{}, MCPToken{}, err
	}
	acc, err := s.validateMCPTokenForAccount(ctx, t, now)
	if err != nil {
		return Account{}, MCPToken{}, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE auth_mcp_tokens SET last_used_at=? WHERE token_id=? AND revoked_at=0 AND expires_at>?`,
		now.Unix(), t.ID, now.Unix()); err != nil {
		return Account{}, MCPToken{}, err
	}
	t.LastUsedAt = now.Unix()
	return acc, t, nil
}

// CheckMCPTokenActive re-checks that a token_id still belongs to actorID and
// remains valid (used by later confirmation flows). It does not update
// last_used_at.
func (s *Store) CheckMCPTokenActive(ctx context.Context, actorID, tokenID string, now time.Time) (MCPToken, error) {
	if actorID == "" || len(actorID) > 128 || tokenID == "" || len(tokenID) > 128 {
		return MCPToken{}, ErrInvalid
	}
	now = mcpNow(now)
	t, err := s.findMCPTokenByID(ctx, actorID, tokenID)
	if err != nil {
		return MCPToken{}, err
	}
	if _, err := s.validateMCPTokenForAccount(ctx, t, now); err != nil {
		return MCPToken{}, err
	}
	return t, nil
}
