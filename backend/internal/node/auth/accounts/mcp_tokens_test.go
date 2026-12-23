package accounts_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
	_ "modernc.org/sqlite"
)

func openMCPTokenStore(t *testing.T) (*accounts.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "auth.db")
	store, err := accounts.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ctx := context.Background()
	if err := store.Create(ctx, accounts.Account{ActorID: "user-1", Login: "user1", Role: "user", Status: accounts.StatusActive, TelegramUserID: 1001}); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, accounts.Account{ActorID: "user-unbound", Login: "user2", Role: "user", Status: accounts.StatusActive}); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, accounts.Account{ActorID: "user-pending", Login: "user3", Role: "user", Status: accounts.StatusPending, TelegramUserID: 1003}); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, accounts.Account{ActorID: "admin-1", Login: "admin1", Role: "admin", Status: accounts.StatusActive, TelegramUserID: 2001}); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, accounts.Account{ActorID: "admin-2", Login: "admin2", Role: "admin", Status: accounts.StatusActive, TelegramUserID: 2002}); err != nil {
		t.Fatal(err)
	}
	return store, path
}

func auditText(t *testing.T, store *accounts.Store) string {
	t.Helper()
	events, err := store.Audit(context.Background(), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, ev := range events {
		out.WriteString(ev.Action + "|" + ev.Outcome + "|" + ev.Detail + "\n")
	}
	return out.String()
}

func TestMCPTokenIssueListAuthAndAudit(t *testing.T) {
	ctx := context.Background()
	store, path := openMCPTokenStore(t)
	now := time.Unix(1_800_000_000, 0)

	issued, err := store.IssueMCPToken(ctx, "user-1", "  My Agent  ", []string{mcpaccess.ScopeProfilesRead}, 90*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(issued.Token) != 43 {
		t.Fatalf("raw token length=%d", len(issued.Token))
	}
	if issued.Record.Name != "My Agent" || len(issued.Record.Scopes) != 1 || issued.Record.Scopes[0] != mcpaccess.ScopeProfilesRead {
		t.Fatalf("issued record: %+v", issued.Record)
	}
	if issued.Record.ExpiresAt != now.Add(90*24*time.Hour).Unix() {
		t.Fatalf("expires_at=%d", issued.Record.ExpiresAt)
	}

	// The database stores only a SHA-256 hex hash, never the raw token.
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var hash, storedScopes string
	if err := db.QueryRow(`SELECT token_hash, scopes FROM auth_mcp_tokens WHERE token_id=?`, issued.Record.ID).Scan(&hash, &storedScopes); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(issued.Token))
	wantHash := hex.EncodeToString(sum[:])
	if hash != wantHash || hash == issued.Token || len(hash) != 64 {
		t.Fatalf("stored hash mismatch")
	}
	if strings.Contains(hash, issued.Token) || strings.Contains(storedScopes, issued.Token) {
		t.Fatal("raw token stored")
	}
	if storedScopes != `["profiles:read"]` {
		t.Fatalf("stored scopes=%s", storedScopes)
	}

	// List returns own metadata only and no raw/hash representation.
	list, err := store.ListMCPTokens(ctx, "user-1")
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v len=%d", err, len(list))
	}
	if list[0].ID != issued.Record.ID || list[0].Name != "My Agent" || list[0].RevokedAt != 0 || list[0].LastUsedAt != 0 {
		t.Fatalf("listed token: %+v", list[0])
	}
	if other, err := store.ListMCPTokens(ctx, "admin-1"); err != nil || len(other) != 0 {
		t.Fatalf("other actor list: %v len=%d", err, len(other))
	}

	// Authentication resolves the hash, updates last_used_at and returns the
	// current account and scopes.
	acc, token, err := store.AuthenticateMCPToken(ctx, issued.Token, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if acc.ActorID != "user-1" || acc.Role != "user" || token.ID != issued.Record.ID || token.LastUsedAt != now.Add(time.Hour).Unix() {
		t.Fatalf("auth result: %+v %+v", acc, token)
	}
	if _, _, err := store.AuthenticateMCPToken(ctx, "not-a-real-token", now); !errors.Is(err, accounts.ErrMCPTokenInvalid) {
		t.Fatalf("unknown token: %v", err)
	}
	if _, err := store.CheckMCPTokenActive(ctx, "admin-1", issued.Record.ID, now); !errors.Is(err, accounts.ErrMCPTokenNotFound) {
		t.Fatalf("foreign check: %v", err)
	}
	if _, err := store.CheckMCPTokenActive(ctx, "user-1", issued.Record.ID, now); err != nil {
		t.Fatalf("active check: %v", err)
	}

	// Audit mentions the token id only, never the raw token or hash.
	audit := auditText(t, store)
	if !strings.Contains(audit, "mcp_token_issue|Allowed|token_id="+issued.Record.ID) {
		t.Fatalf("missing issue audit: %s", audit)
	}
	if strings.Contains(audit, issued.Token) || strings.Contains(audit, wantHash) {
		t.Fatalf("secret leaked in audit: %s", audit)
	}
}

func TestMCPTokenIssueGuardsAndScopeValidation(t *testing.T) {
	ctx := context.Background()
	store, _ := openMCPTokenStore(t)
	now := time.Unix(1_800_000_000, 0)

	if _, err := store.IssueMCPToken(ctx, "user-unbound", "agent", []string{mcpaccess.ScopeProfilesRead}, time.Hour, now); !errors.Is(err, accounts.ErrMCPTelegramRequired) {
		t.Fatalf("unbound issue: %v", err)
	}
	if _, err := store.IssueMCPToken(ctx, "user-pending", "agent", []string{mcpaccess.ScopeProfilesRead}, time.Hour, now); !errors.Is(err, accounts.ErrInactive) {
		t.Fatalf("inactive issue: %v", err)
	}
	if _, err := store.IssueMCPToken(ctx, "user-1", "   ", []string{mcpaccess.ScopeProfilesRead}, time.Hour, now); !errors.Is(err, accounts.ErrMCPTokenNameInvalid) {
		t.Fatalf("invalid name: %v", err)
	}
	if _, err := store.IssueMCPToken(ctx, "user-1", strings.Repeat("a", 65), []string{mcpaccess.ScopeProfilesRead}, time.Hour, now); !errors.Is(err, accounts.ErrMCPTokenNameInvalid) {
		t.Fatalf("long name: %v", err)
	}
	cases := []struct {
		actor  string
		scopes []string
		want   error
	}{
		{"user-1", nil, mcpaccess.ErrInvalidScopes},
		{"user-1", []string{"unknown:scope"}, mcpaccess.ErrInvalidScopes},
		{"user-1", []string{mcpaccess.ScopeProfilesRead, mcpaccess.ScopeProfilesRead}, mcpaccess.ErrInvalidScopes},
		{"user-1", []string{mcpaccess.ScopeProfilesRead, mcpaccess.ScopeRequestsRead}, mcpaccess.ErrInvalidScopes},
		{"admin-1", []string{mcpaccess.ScopeProfilesRead}, mcpaccess.ErrInvalidScopes},
		{"admin-1", []string{mcpaccess.ScopeServersRead, mcpaccess.ScopeOperationsRead}, nil},
		{"user-1", []string{mcpaccess.ScopeProfilesExport, mcpaccess.ScopeProfilesRead, mcpaccess.ScopeProfilesWrite}, nil},
	}
	for i, tc := range cases {
		_, err := store.IssueMCPToken(ctx, tc.actor, "agent", tc.scopes, time.Hour, now)
		if tc.want == nil && err != nil {
			t.Fatalf("case %d unexpected: %v", i, err)
		}
		if tc.want != nil && !errors.Is(err, tc.want) {
			t.Fatalf("case %d err=%v want=%v", i, err, tc.want)
		}
	}
	// Admin scopes are canonicalized (sorted) and persisted.
	issued, err := store.IssueMCPToken(ctx, "admin-1", "servers", []string{mcpaccess.ScopeOperationsRead, mcpaccess.ScopeServersRead}, time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(issued.Record.Scopes) != 2 || issued.Record.Scopes[0] != mcpaccess.ScopeOperationsRead || issued.Record.Scopes[1] != mcpaccess.ScopeServersRead {
		t.Fatalf("scopes not sorted: %v", issued.Record.Scopes)
	}
	if _, err := store.IssueMCPToken(ctx, "user-1", "agent", []string{mcpaccess.ScopeProfilesRead}, 0, now); !errors.Is(err, accounts.ErrInvalid) {
		t.Fatalf("zero ttl: %v", err)
	}
	audit := auditText(t, store)
	if !strings.Contains(audit, "mcp_token_issue|Denied|telegram_required") || !strings.Contains(audit, "mcp_token_issue|Denied|invalid_scopes") {
		t.Fatalf("missing denial audit: %s", audit)
	}
}

func TestMCPTokenRevokeExpiryUnboundAndRoleMismatch(t *testing.T) {
	ctx := context.Background()
	store, path := openMCPTokenStore(t)
	now := time.Unix(1_800_000_000, 0)

	userTok, err := store.IssueMCPToken(ctx, "user-1", "user", []string{mcpaccess.ScopeProfilesRead}, time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	adminTok, err := store.IssueMCPToken(ctx, "admin-1", "admin", []string{mcpaccess.ScopeServersRead}, time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	// Revoke is own-only and does not leak another actor's token.
	if err := store.RevokeMCPToken(ctx, "user-1", adminTok.Record.ID, now); !errors.Is(err, accounts.ErrMCPTokenNotFound) {
		t.Fatalf("foreign revoke: %v", err)
	}
	if err := store.RevokeMCPToken(ctx, "user-1", userTok.Record.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AuthenticateMCPToken(ctx, userTok.Token, now.Add(2*time.Minute)); !errors.Is(err, accounts.ErrMCPTokenRevoked) {
		t.Fatalf("revoked auth: %v", err)
	}
	if _, err := store.CheckMCPTokenActive(ctx, "user-1", userTok.Record.ID, now.Add(2*time.Minute)); !errors.Is(err, accounts.ErrMCPTokenRevoked) {
		t.Fatalf("revoked check: %v", err)
	}
	// Repeated revoke is idempotent.
	if err := store.RevokeMCPToken(ctx, "user-1", userTok.Record.ID, now.Add(3*time.Minute)); err != nil {
		t.Fatalf("repeat revoke: %v", err)
	}
	list, err := store.ListMCPTokens(ctx, "user-1")
	if err != nil || len(list) != 1 || list[0].RevokedAt != now.Add(time.Minute).Unix() || list[0].Active(now.Add(time.Minute), "user") {
		t.Fatalf("revoked list: %v %+v", err, list)
	}

	// Expired token fails closed.
	if _, _, err := store.AuthenticateMCPToken(ctx, adminTok.Token, now.Add(2*time.Hour)); !errors.Is(err, accounts.ErrMCPTokenExpired) {
		t.Fatalf("expired auth: %v", err)
	}

	// Role downgrade invalidates admin-scoped tokens immediately.
	admin2, err := store.FindByActor(ctx, "admin-2")
	if err != nil {
		t.Fatal(err)
	}
	_ = admin2
	if _, err := store.SetRole(ctx, "admin-1", "user", 1); err != nil {
		t.Fatalf("role downgrade: %v (admin-2 exists)", err)
	}
	if _, _, err := store.AuthenticateMCPToken(ctx, adminTok.Token, now.Add(time.Minute)); !errors.Is(err, accounts.ErrMCPTokenRoleMismatch) {
		t.Fatalf("role mismatch auth: %v", err)
	}
	if _, err := store.CheckMCPTokenActive(ctx, "admin-1", adminTok.Record.ID, now.Add(time.Minute)); !errors.Is(err, accounts.ErrMCPTokenRoleMismatch) {
		t.Fatalf("role mismatch check: %v", err)
	}

	// Unbinding Telegram after issuance invalidates a valid token immediately.
	freshUserTok, err := store.IssueMCPToken(ctx, "user-1", "fresh", []string{mcpaccess.ScopeProfilesRead}, time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE auth_accounts SET telegram_user_id=NULL WHERE actor_id='user-1'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AuthenticateMCPToken(ctx, freshUserTok.Token, now.Add(time.Minute)); !errors.Is(err, accounts.ErrMCPTelegramRequired) {
		t.Fatalf("unbound auth: %v", err)
	}

	// Inactive account invalidates token immediately as well.
	if _, err := db.Exec(`UPDATE auth_accounts SET status='rejected', telegram_user_id=1001 WHERE actor_id='user-1'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AuthenticateMCPToken(ctx, freshUserTok.Token, now.Add(2*time.Minute)); !errors.Is(err, accounts.ErrMCPTokenInactive) {
		t.Fatalf("inactive auth: %v", err)
	}

	audit := auditText(t, store)
	if !strings.Contains(audit, "mcp_token_revoke|Allowed") || !strings.Contains(audit, "mcp_token_revoke|Denied|not_found") {
		t.Fatalf("missing revoke audit: %s", audit)
	}
	if strings.Contains(audit, userTok.Token) || strings.Contains(audit, adminTok.Token) {
		t.Fatalf("token leaked in audit: %s", audit)
	}
}
