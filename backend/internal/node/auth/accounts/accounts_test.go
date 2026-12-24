package accounts_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	_ "modernc.org/sqlite"
)

func TestTelegramLoginTokenLifecycle(t *testing.T) {
	ctx := context.Background()
	store, err := accounts.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Unix(1_700_000_000, 0)
	if err := store.Create(ctx, accounts.Account{ActorID: "user-1", Login: "user1", Role: "user", TelegramUserID: 42}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreatePending(ctx, accounts.Account{ActorID: "pending-1", Login: "pending1", Role: "user", TelegramUserID: 43}); err != nil {
		t.Fatal(err)
	}
	start, err := store.IssueTelegramLoginToken(ctx, now)
	if err != nil || start.Token == "" || start.PollToken == "" || start.Token == start.PollToken || !start.ExpiresAt.Equal(now.Add(accounts.TelegramLoginTokenTTL)) {
		t.Fatalf("issue login token: %+v %v", start, err)
	}
	pending, _, err := store.ExchangeTelegramLoginToken(ctx, start.Token, start.PollToken, now)
	if err != nil || !pending {
		t.Fatalf("pending exchange: pending=%v err=%v", pending, err)
	}
	if _, _, err := store.ExchangeTelegramLoginToken(ctx, start.Token, "wrong-poll-token", now); !errors.Is(err, accounts.ErrLoginTokenInvalid) {
		t.Fatalf("mismatched poll token: %v", err)
	}
	if _, err := store.ClaimTelegramLoginToken(ctx, start.Token, 999, now); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("unbound claim: %v", err)
	}
	if _, _, err := store.ExchangeTelegramLoginToken(ctx, start.Token, start.PollToken, now); !errors.Is(err, accounts.ErrLoginTokenInvalid) {
		t.Fatalf("consumed request was reusable: %v", err)
	}

	inactive, err := store.IssueTelegramLoginToken(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimTelegramLoginToken(ctx, inactive.Token, 43, now); !errors.Is(err, accounts.ErrInactive) {
		t.Fatalf("inactive account claim: %v", err)
	}
	if _, _, err := store.ExchangeTelegramLoginToken(ctx, inactive.Token, inactive.PollToken, now); !errors.Is(err, accounts.ErrLoginTokenInvalid) {
		t.Fatalf("inactive request was reusable: %v", err)
	}

	approved, err := store.IssueTelegramLoginToken(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := store.ClaimTelegramLoginToken(ctx, approved.Token, 42, now)
	if err != nil || acc.ActorID != "user-1" {
		t.Fatalf("claim approved: %+v %v", acc, err)
	}
	if _, err := store.ClaimTelegramLoginToken(ctx, approved.Token, 42, now); !errors.Is(err, accounts.ErrLoginTokenInvalid) {
		t.Fatalf("approved claim repeated: %v", err)
	}
	pending, acc, err = store.ExchangeTelegramLoginToken(ctx, approved.Token, approved.PollToken, now)
	if err != nil || pending || acc.ActorID != "user-1" {
		t.Fatalf("approved exchange: pending=%v acc=%+v err=%v", pending, acc, err)
	}
	if _, _, err := store.ExchangeTelegramLoginToken(ctx, approved.Token, approved.PollToken, now); !errors.Is(err, accounts.ErrLoginTokenInvalid) {
		t.Fatalf("approved request reused: %v", err)
	}

	expired, err := store.IssueTelegramLoginToken(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	later := now.Add(accounts.TelegramLoginTokenTTL + time.Second)
	if _, _, err := store.ExchangeTelegramLoginToken(ctx, expired.Token, expired.PollToken, later); !errors.Is(err, accounts.ErrLoginTokenExpired) {
		t.Fatalf("expired exchange: %v", err)
	}
	expiredClaim, err := store.IssueTelegramLoginToken(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimTelegramLoginToken(ctx, expiredClaim.Token, 42, later); !errors.Is(err, accounts.ErrLoginTokenExpired) {
		t.Fatalf("expired claim: %v", err)
	}
}

func TestUpdateDisplayName(t *testing.T) {
	ctx := context.Background()
	store, err := accounts.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Create(ctx, accounts.Account{ActorID: "user-1", Login: "user1", Role: "user", DisplayName: "Old"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateDisplayName(ctx, "", "Name"); !errors.Is(err, accounts.ErrInvalid) {
		t.Fatalf("empty actor: %v", err)
	}
	if err := store.UpdateDisplayName(ctx, "user-1", strings.Repeat("x", 129)); !errors.Is(err, accounts.ErrInvalid) {
		t.Fatalf("long name: %v", err)
	}
	if err := store.UpdateDisplayName(ctx, "user-1", "Bad\nName"); !errors.Is(err, accounts.ErrInvalid) {
		t.Fatalf("control char: %v", err)
	}
	if err := store.UpdateDisplayName(ctx, "missing", "Name"); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("missing actor: %v", err)
	}
	if err := store.UpdateDisplayName(ctx, "user-1", "Новое имя"); err != nil {
		t.Fatalf("update: %v", err)
	}
	acc, err := store.FindByActor(ctx, "user-1")
	if err != nil || acc.DisplayName != "Новое имя" {
		t.Fatalf("updated account: %+v %v", acc, err)
	}
	if err := store.UpdateDisplayName(ctx, "user-1", ""); err != nil {
		t.Fatalf("clear name: %v", err)
	}
	acc, err = store.FindByActor(ctx, "user-1")
	if err != nil || acc.DisplayName != "" {
		t.Fatalf("cleared account: %+v %v", acc, err)
	}
}

func TestSetRoleGuardsAndOptimisticConcurrency(t *testing.T) {
	ctx := context.Background()
	store, err := accounts.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, a := range []accounts.Account{
		{ActorID: "admin-1", Login: "admin1", Role: "admin"},
		{ActorID: "admin-2", Login: "admin2", Role: "admin"},
		{ActorID: "user-1", Login: "user1", Role: "user"},
	} {
		if err := store.Create(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.CreatePending(ctx, accounts.Account{ActorID: "reg-1", Login: "pending", Role: "user"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetRole(ctx, "missing", "user", 1); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := store.SetRole(ctx, "reg-1", "user", 1); !errors.Is(err, accounts.ErrInactive) {
		t.Fatalf("pending: %v", err)
	}
	if _, err := store.SetRole(ctx, "user-1", "superadmin", 1); !errors.Is(err, accounts.ErrInvalidRole) {
		t.Fatalf("unknown role: %v", err)
	}
	if _, err := store.SetRole(ctx, "user-1", "admin", 2); !errors.Is(err, accounts.ErrVersionConflict) {
		t.Fatalf("version conflict: %v", err)
	}
	updated, err := store.SetRole(ctx, "user-1", "admin", 1)
	if err != nil || updated.Role != "admin" || updated.RoleVersion != 2 {
		t.Fatalf("promote: %+v %v", updated, err)
	}
	if _, err := store.SetRole(ctx, "user-1", "user", 2); err != nil {
		t.Fatalf("demote promoted user: %v", err)
	}
	if _, err := store.SetRole(ctx, "admin-1", "user", 1); err != nil {
		t.Fatalf("demote one of two admins: %v", err)
	}
	if _, err := store.SetRole(ctx, "admin-2", "user", 1); !errors.Is(err, accounts.ErrLastAdmin) {
		t.Fatalf("last admin removed: %v", err)
	}
}

func TestPasswordResetStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	store, err := accounts.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Create(ctx, accounts.Account{ActorID: "user-1", Login: "user1", PasswordHash: "old-hash", Role: "user"}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreatePending(ctx, accounts.Account{ActorID: "pending-1", Login: "pending1", Role: "user"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreatePasswordReset(ctx, "pending-1", "new-hash"); !errors.Is(err, accounts.ErrInactive) {
		t.Fatalf("pending account reset: %v", err)
	}
	first, err := store.CreatePasswordReset(ctx, "user-1", "hash-1")
	if err != nil || first.Status != accounts.PasswordResetPending || first.RequestID == "" || first.Login != "user1" {
		t.Fatalf("create reset: %+v %v", first, err)
	}
	// A second pending submission for the same account replaces the hash and reuses the request id.
	second, err := store.CreatePasswordReset(ctx, "user-1", "hash-2")
	if err != nil || second.RequestID != first.RequestID || !strings.HasPrefix(second.RequestID, "reset-") {
		t.Fatalf("replace pending reset: %+v %v", second, err)
	}
	approved, changed, err := store.DecidePasswordReset(ctx, first.RequestID, true, "", "admin-1")
	if err != nil || !changed || approved.Status != accounts.PasswordResetApproved || approved.PasswordHash != "" {
		t.Fatalf("approve reset: %+v changed=%v err=%v", approved, changed, err)
	}
	account, err := store.FindByActor(ctx, "user-1")
	if err != nil || account.PasswordHash != "hash-2" {
		t.Fatalf("approved hash not applied: %+v %v", account, err)
	}
	again, changed, err := store.DecidePasswordReset(ctx, first.RequestID, true, "", "admin-1")
	if err != nil || changed || again.Status != accounts.PasswordResetApproved {
		t.Fatalf("idempotent approve: %+v changed=%v err=%v", again, changed, err)
	}
	if _, _, err := store.DecidePasswordReset(ctx, first.RequestID, false, "late reject", "admin-1"); !errors.Is(err, accounts.ErrConflict) {
		t.Fatalf("opposite decision: %v", err)
	}
	rejectedReq, err := store.CreatePasswordReset(ctx, "user-1", "hash-3")
	if err != nil {
		t.Fatal(err)
	}
	rejected, changed, err := store.DecidePasswordReset(ctx, rejectedReq.RequestID, false, "synthetic reject", "admin-1")
	if err != nil || !changed || rejected.Status != accounts.PasswordResetRejected || rejected.PasswordHash != "" || rejected.DecisionReason != "synthetic reject" {
		t.Fatalf("reject reset: %+v changed=%v err=%v", rejected, changed, err)
	}
	account, err = store.FindByActor(ctx, "user-1")
	if err != nil || account.PasswordHash != "hash-2" {
		t.Fatalf("reject changed password: %+v %v", account, err)
	}
	listed, err := store.ListPasswordResets(ctx)
	if err != nil || len(listed) != 2 {
		t.Fatalf("list resets: %+v %v", listed, err)
	}
}

func TestLegacyRolesMigrateToAdmin(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "auth.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE auth_accounts (
		actor_id TEXT PRIMARY KEY NOT NULL,
		login TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL DEFAULT '',
		role TEXT NOT NULL CHECK(role IN ('web-admin','desktop-admin','user')),
		telegram_user_id INTEGER UNIQUE,
		status TEXT NOT NULL DEFAULT 'active',
		display_name TEXT NOT NULL DEFAULT '',
		self_registered INTEGER NOT NULL DEFAULT 0,
		decision_reason TEXT NOT NULL DEFAULT '',
		decided_by TEXT NOT NULL DEFAULT '',
		decided_at INTEGER NOT NULL DEFAULT 0,
		role_version INTEGER NOT NULL DEFAULT 1,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][]any{
		{"admin-1", "admin1", "web-admin"},
		{"admin-2", "admin2", "desktop-admin"},
		{"user-1", "user1", "user"},
	} {
		if _, err := db.Exec(`INSERT INTO auth_accounts(actor_id,login,role,created_at,updated_at) VALUES(?,?,?,1,1)`, row...); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := accounts.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, id := range []string{"admin-1", "admin-2"} {
		acc, err := store.FindByActor(ctx, id)
		if err != nil || acc.Role != "admin" {
			t.Fatalf("migrated %s: %+v %v", id, acc, err)
		}
	}
	updated, err := store.SetRole(ctx, "user-1", "admin", 1)
	if err != nil || updated.Role != "admin" || updated.RoleVersion != 2 {
		t.Fatalf("promote after migration: %+v %v", updated, err)
	}
}
