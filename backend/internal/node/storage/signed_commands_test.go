package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestSignedAcceptanceRollsBackAndEnforcesStableEnvelope(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.db.Exec(`CREATE TRIGGER reject_signed BEFORE INSERT ON signed_commands BEGIN SELECT RAISE(ABORT, 'simulated failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcceptSigned(ctx, cmd, []byte("signed")); err == nil {
		t.Fatal("expected failure")
	}
	if _, err := store.Get(ctx, "op"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("partial operation persisted: %v", err)
	}
	if _, err := store.db.Exec("DROP TRIGGER reject_signed"); err != nil {
		t.Fatal(err)
	}
	if created, err := store.AcceptSigned(ctx, cmd, []byte("signed")); err != nil || !created {
		t.Fatalf("create=%v err=%v", created, err)
	}
	if created, err := store.AcceptSigned(ctx, cmd, []byte("signed")); err != nil || created {
		t.Fatalf("repeat=%v err=%v", created, err)
	}
	if _, err := store.AcceptSigned(ctx, cmd, []byte("different")); !errors.Is(err, ErrEnvelopeMismatch) {
		t.Fatalf("changed envelope: %v", err)
	}
	cmd.ProfileID = "other"
	if _, err := store.AcceptSigned(ctx, cmd, []byte("signed")); !errors.Is(err, ErrOperationIDReuse) {
		t.Fatalf("changed command: %v", err)
	}
}
