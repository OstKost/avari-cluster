package runtime_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

func TestTwoNodePendingAndOwnerRuntimeRecovery(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pathA := filepath.Join(dir, "a.db")
	pathB := filepath.Join(dir, "b.db")
	a, err := storage.Open(pathA)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op-1", ProfileID: "profile-1", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	if _, err := a.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = storage.Open(pathA)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	pending, err := a.Get(ctx, cmd.OperationID)
	if err != nil || pending.Status != storage.AcceptedLocally {
		t.Fatalf("local acceptance=%+v err=%v", pending, err)
	}
	b, err := storage.Open(pathB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Accept(ctx, pending.Command); err != nil {
		t.Fatal(err)
	}
	decision, err := b.Decide(ctx, "node-b", cmd.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ImportDecision(ctx, "node-b", cmd.OperationID, decision); err != nil {
		t.Fatal(err)
	}
	gate := &fakeGate{actual: map[string]profiles.Profile{}, loseResponse: true}
	reconciler := &runtime.Reconciler{Store: b, Gate: gate, Guard: &executionGuard{}}
	if err := reconciler.Reconcile(ctx, cmd.OperationID); err == nil {
		t.Fatal("expected lost runtime response")
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	b, err = storage.Open(pathB)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	reconciler.Store = b
	if err := reconciler.Reconcile(ctx, cmd.OperationID); err != nil {
		t.Fatal(err)
	}
	ownerOperation, err := b.Get(ctx, cmd.OperationID)
	if err != nil || ownerOperation.Status != storage.Applied {
		t.Fatalf("owner=%+v err=%v", ownerOperation, err)
	}
	if gate.mutations != 1 {
		t.Fatalf("mutations=%d", gate.mutations)
	}
	observation, err := gate.Observe(ctx, cmd.ProfileID)
	if err != nil || observation == nil {
		t.Fatalf("observation=%+v err=%v", observation, err)
	}
	for range 2 {
		if err := a.ImportRuntimeConfirmation(ctx, "node-b", cmd.OperationID, *observation); err != nil {
			t.Fatal(err)
		}
	}
	replicaOperation, err := a.Get(ctx, cmd.OperationID)
	if err != nil || replicaOperation.Status != storage.Applied {
		t.Fatalf("replica=%+v err=%v", replicaOperation, err)
	}
	if created, err := b.Accept(ctx, cmd); err != nil || created {
		t.Fatalf("duplicate created=%v err=%v", created, err)
	}
	if _, err := a.RuntimeJob(ctx, cmd.OperationID); err != storage.ErrNotFound {
		t.Fatalf("replica runtime job: %v", err)
	}
}
