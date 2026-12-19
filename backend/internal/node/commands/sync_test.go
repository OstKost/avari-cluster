package commands_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

func TestSignedPendingDeliveryIsRetriedAndOwnerReauthorizes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	source, err := storage.Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	owner, err := storage.Open(filepath.Join(dir, "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	auth := &authorizer{allow: true}
	a, err := commands.New("a", source, auth)
	if err != nil {
		t.Fatal(err)
	}
	b, err := commands.New("b", owner, auth)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := a.Submit(ctx, cmd, []byte("signed:op")); err != nil {
		t.Fatal(err)
	}
	other := cmd
	other.OperationID = "other"
	other.OwnerID = "c"
	if _, err := a.Submit(ctx, other, []byte("signed:other")); err != nil {
		t.Fatal(err)
	}
	if cursor, err := commands.SyncPending(ctx, source, b, "b", 0, 10); err != nil || cursor == 0 {
		t.Fatalf("cursor=%d err=%v", cursor, err)
	}
	op, err := owner.Get(ctx, "op")
	if err != nil || op.Status != storage.Applying {
		t.Fatalf("owner=%+v err=%v", op, err)
	}
	if _, err := owner.Get(ctx, "other"); err != storage.ErrNotFound {
		t.Fatalf("foreign owner delivered: %v", err)
	}
	if cursor, err := commands.SyncPending(ctx, source, b, "b", 0, 10); err != nil || cursor == 0 {
		t.Fatalf("retry cursor=%d err=%v", cursor, err)
	}
	auth.allow = false
	if _, err := commands.SyncPending(ctx, source, b, "b", 0, 10); err == nil {
		t.Fatal("revoked command accepted")
	}
}
