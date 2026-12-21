package accounts_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
)

func TestSetRoleGuardsAndOptimisticConcurrency(t *testing.T) {
	ctx := context.Background()
	store, err := accounts.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, a := range []accounts.Account{
		{ActorID: "admin-1", Login: "admin1", Role: "web-admin"},
		{ActorID: "admin-2", Login: "admin2", Role: "web-admin"},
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
	if _, err := store.SetRole(ctx, "user-1", "desktop-admin", 1); !errors.Is(err, accounts.ErrInvalidRole) {
		t.Fatalf("desktop role: %v", err)
	}
	if _, err := store.SetRole(ctx, "user-1", "web-admin", 2); !errors.Is(err, accounts.ErrVersionConflict) {
		t.Fatalf("version conflict: %v", err)
	}
	updated, err := store.SetRole(ctx, "user-1", "web-admin", 1)
	if err != nil || updated.Role != "web-admin" || updated.RoleVersion != 2 {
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
