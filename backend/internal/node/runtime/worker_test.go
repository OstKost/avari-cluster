package runtime_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

type unavailableGate struct {
	*fakeGate
	unavailableID string
}

func (g *unavailableGate) Observe(ctx context.Context, id string) (*profiles.Profile, error) {
	if id == g.unavailableID {
		return nil, errors.New("unavailable")
	}
	return g.fakeGate.Observe(ctx, id)
}

func TestWorkerRetriesAndContinuesOtherProfiles(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "node.db")
	store, first := prepare(t, path)
	second := profiles.Command{OperationID: "op-2", ProfileID: "other", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, second); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, second.OwnerID, second.OperationID); err != nil {
		t.Fatal(err)
	}
	gate := &unavailableGate{fakeGate: &fakeGate{actual: map[string]profiles.Profile{}}, unavailableID: first.ProfileID}
	worker := runtime.Worker{Store: store, Reconciler: &runtime.Reconciler{Store: store, Gate: gate, Guard: &executionGuard{}}}
	cursor, err := worker.RunBatch(ctx, 0, 10)
	if err == nil || cursor == 0 {
		t.Fatalf("cursor=%d err=%v", cursor, err)
	}
	firstOp, _ := store.Get(ctx, first.OperationID)
	secondOp, _ := store.Get(ctx, second.OperationID)
	if firstOp.Status != storage.Applying || secondOp.Status != storage.Applied {
		t.Fatalf("first=%s second=%s", firstOp.Status, secondOp.Status)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	gate.unavailableID = ""
	worker.Store = store
	worker.Reconciler.Store = store
	if _, err := worker.RunBatch(ctx, 0, 10); err != nil {
		t.Fatal(err)
	}
	firstOp, err = store.Get(ctx, first.OperationID)
	if err != nil || firstOp.Status != storage.Applied {
		t.Fatalf("first=%+v err=%v", firstOp, err)
	}
}

func TestWorkerProcessesOnlyEarliestPendingVersionOfProfile(t *testing.T) {
	ctx := context.Background()
	store, first := prepare(t, filepath.Join(t.TempDir(), "node.db"))
	defer store.Close()
	revoke := profiles.Command{OperationID: "op-2", ProfileID: first.ProfileID, OwnerID: first.OwnerID, Kind: profiles.Revoke, ExpectedVersion: 1}
	if _, err := store.Accept(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, revoke.OwnerID, revoke.OperationID); err != nil {
		t.Fatal(err)
	}
	gate := &fakeGate{actual: map[string]profiles.Profile{}}
	worker := runtime.Worker{Store: store, Reconciler: &runtime.Reconciler{Store: store, Gate: gate, Guard: &executionGuard{}}}
	if _, err := worker.RunBatch(ctx, 0, 10); err != nil {
		t.Fatal(err)
	}
	firstOp, _ := store.Get(ctx, first.OperationID)
	secondOp, _ := store.Get(ctx, revoke.OperationID)
	if firstOp.Status != storage.Applied || secondOp.Status != storage.Applying {
		t.Fatalf("first=%s second=%s", firstOp.Status, secondOp.Status)
	}
	if _, err := worker.RunBatch(ctx, 0, 10); err != nil {
		t.Fatal(err)
	}
	secondOp, _ = store.Get(ctx, revoke.OperationID)
	if secondOp.Status != storage.Applied || !gate.actual[first.ProfileID].Revoked {
		t.Fatalf("second=%s actual=%+v", secondOp.Status, gate.actual[first.ProfileID])
	}
}

func TestWorkerPaginationCanPassFailedFirstJob(t *testing.T) {
	ctx := context.Background()
	store, first := prepare(t, filepath.Join(t.TempDir(), "node.db"))
	defer store.Close()
	second := profiles.Command{OperationID: "op-2", ProfileID: "other", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, second); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, second.OwnerID, second.OperationID); err != nil {
		t.Fatal(err)
	}
	gate := &unavailableGate{fakeGate: &fakeGate{actual: map[string]profiles.Profile{}}, unavailableID: first.ProfileID}
	worker := runtime.Worker{Store: store, Reconciler: &runtime.Reconciler{Store: store, Gate: gate, Guard: &executionGuard{}}}
	cursor, err := worker.RunBatch(ctx, 0, 1)
	if err == nil || cursor == 0 {
		t.Fatalf("cursor=%d err=%v", cursor, err)
	}
	cursor, err = worker.RunBatch(ctx, cursor, 1)
	if err != nil || cursor == 0 {
		t.Fatalf("cursor=%d err=%v", cursor, err)
	}
	secondOp, err := store.Get(ctx, second.OperationID)
	if err != nil || secondOp.Status != storage.Applied {
		t.Fatalf("second=%+v err=%v", secondOp, err)
	}
	cursor, err = worker.RunBatch(ctx, cursor, 1)
	if err != nil || cursor != 0 {
		t.Fatalf("end cursor=%d err=%v", cursor, err)
	}
}
