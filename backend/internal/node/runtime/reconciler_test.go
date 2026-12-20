package runtime_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

type fakeGate struct {
	mu           sync.Mutex
	actual       map[string]profiles.Profile
	mutations    int
	loseResponse bool
	observeError bool
}

func (g *fakeGate) Observe(_ context.Context, id string) (*profiles.Profile, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.observeError {
		return nil, errors.New("unavailable")
	}
	profile, ok := g.actual[id]
	if !ok {
		return nil, nil
	}
	return &profile, nil
}
func (g *fakeGate) Ensure(_ context.Context, _ string, desired profiles.Profile) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	current, ok := g.actual[desired.ID]
	if !ok || current.Version < desired.Version {
		g.actual[desired.ID] = desired
		g.mutations++
	}
	if g.loseResponse {
		g.loseResponse = false
		return errors.New("response lost")
	}
	return nil
}

func prepare(t *testing.T, path string) (*storage.Store, profiles.Command) {
	t.Helper()
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op-1", ProfileID: "profile-1", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(context.Background(), "node-b", cmd.OperationID); err != nil {
		t.Fatal(err)
	}
	return store, cmd
}

func TestLostResponseIsRecoveredAfterRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "node.db")
	store, cmd := prepare(t, path)
	gate := &fakeGate{actual: map[string]profiles.Profile{}, loseResponse: true}
	r := runtime.Reconciler{Store: store, Gate: gate, Guard: &executionGuard{}}
	if err := r.Reconcile(ctx, cmd.OperationID); err == nil {
		t.Fatal("expected lost response")
	}
	operation, err := store.Get(ctx, cmd.OperationID)
	if err != nil || operation.Status != storage.Applying {
		t.Fatalf("operation=%+v err=%v", operation, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r.Store = store
	if err := r.Reconcile(ctx, cmd.OperationID); err != nil {
		t.Fatal(err)
	}
	operation, err = store.Get(ctx, cmd.OperationID)
	if err != nil || operation.Status != storage.Applied {
		t.Fatalf("operation=%+v err=%v", operation, err)
	}
	if err := r.Reconcile(ctx, cmd.OperationID); err != nil {
		t.Fatal(err)
	}
	assertAppliedAudit(t, store, cmd.OperationID, "recovery")
	if gate.mutations != 1 {
		t.Fatalf("mutations=%d", gate.mutations)
	}
}

func TestUnavailableObservationDoesNotConfirm(t *testing.T) {
	ctx := context.Background()
	store, cmd := prepare(t, filepath.Join(t.TempDir(), "node.db"))
	defer store.Close()
	gate := &fakeGate{actual: map[string]profiles.Profile{}, observeError: true}
	if err := (&runtime.Reconciler{Store: store, Gate: gate, Guard: &executionGuard{}}).Reconcile(ctx, cmd.OperationID); err == nil {
		t.Fatal("expected error")
	}
	operation, err := store.Get(ctx, cmd.OperationID)
	if err != nil || operation.Status != storage.Applying || gate.mutations != 0 {
		t.Fatalf("operation=%+v err=%v", operation, err)
	}
}

func TestNewerRuntimeGenerationDoesNotConfirmOldJob(t *testing.T) {
	ctx := context.Background()
	store, cmd := prepare(t, filepath.Join(t.TempDir(), "node.db"))
	defer store.Close()
	gate := &fakeGate{actual: map[string]profiles.Profile{"profile-1": {ID: "profile-1", OwnerID: "node-b", Protocol: "awg", Version: 2, Revoked: true}}}
	if err := (&runtime.Reconciler{Store: store, Gate: gate, Guard: &executionGuard{}}).Reconcile(ctx, cmd.OperationID); !errors.Is(err, runtime.ErrObservationMismatch) {
		t.Fatalf("expected mismatch, got %v", err)
	}
	operation, err := store.Get(ctx, cmd.OperationID)
	if err != nil || operation.Status != storage.Applying || gate.mutations != 0 {
		t.Fatalf("operation=%+v err=%v", operation, err)
	}
}

func TestRevokeRequiresRuntimeConfirmation(t *testing.T) {
	ctx := context.Background()
	store, create := prepare(t, filepath.Join(t.TempDir(), "node.db"))
	defer store.Close()
	gate := &fakeGate{actual: map[string]profiles.Profile{}}
	reconciler := &runtime.Reconciler{Store: store, Gate: gate, Guard: &executionGuard{}}
	if err := reconciler.Reconcile(ctx, create.OperationID); err != nil {
		t.Fatal(err)
	}
	assertAppliedAudit(t, store, create.OperationID, "runtime")
	revoke := profiles.Command{OperationID: "op-2", ProfileID: create.ProfileID, OwnerID: create.OwnerID, Kind: profiles.Revoke, ExpectedVersion: 1}
	if _, err := store.Accept(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, revoke.OwnerID, revoke.OperationID); err != nil {
		t.Fatal(err)
	}
	gate.observeError = true
	if err := reconciler.Reconcile(ctx, revoke.OperationID); err == nil {
		t.Fatal("expected observation error")
	}
	operation, err := store.Get(ctx, revoke.OperationID)
	if err != nil || operation.Status != storage.Applying {
		t.Fatalf("premature completion: %+v, %v", operation, err)
	}
	gate.observeError = false
	if err := reconciler.Reconcile(ctx, revoke.OperationID); err != nil {
		t.Fatal(err)
	}
	operation, err = store.Get(ctx, revoke.OperationID)
	if err != nil || operation.Status != storage.Applied {
		t.Fatalf("revoke result: %+v, %v", operation, err)
	}
	if actual := gate.actual[create.ProfileID]; !actual.Revoked || actual.Version != 2 {
		t.Fatalf("runtime state: %+v", actual)
	}
}

type failedConfirmStore struct {
	*storage.Store
	fail bool
}

func (s *failedConfirmStore) ConfirmRuntime(ctx context.Context, id string, observed profiles.Profile) error {
	if s.fail {
		s.fail = false
		return errors.New("simulated database failure")
	}
	return s.Store.ConfirmRuntime(ctx, id, observed)
}

func TestConfirmationFailureDoesNotRepeatMutation(t *testing.T) {
	ctx := context.Background()
	store, cmd := prepare(t, filepath.Join(t.TempDir(), "node.db"))
	defer store.Close()
	gate := &fakeGate{actual: map[string]profiles.Profile{}}
	wrapped := &failedConfirmStore{Store: store, fail: true}
	reconciler := &runtime.Reconciler{Store: wrapped, Gate: gate, Guard: &executionGuard{}}
	if err := reconciler.Reconcile(ctx, cmd.OperationID); err == nil {
		t.Fatal("expected confirmation failure")
	}
	operation, err := store.Get(ctx, cmd.OperationID)
	if err != nil || operation.Status != storage.Applying {
		t.Fatalf("operation=%+v err=%v", operation, err)
	}
	if err := reconciler.Reconcile(ctx, cmd.OperationID); err != nil {
		t.Fatal(err)
	}
	if gate.mutations != 1 {
		t.Fatalf("mutations=%d", gate.mutations)
	}
}

type executionGuard struct {
	denied bool
	calls  int
}

func (g *executionGuard) AuthorizeExecution(context.Context, string) error {
	g.calls++
	if g.denied {
		return errors.New("grant revoked")
	}
	return nil
}

func TestPendingJobRequiresCurrentAuthorization(t *testing.T) {
	ctx := context.Background()
	store, cmd := prepare(t, filepath.Join(t.TempDir(), "node.db"))
	defer store.Close()
	gate := &fakeGate{actual: map[string]profiles.Profile{}}
	guard := &executionGuard{denied: true}
	reconciler := &runtime.Reconciler{Store: store, Gate: gate, Guard: guard}
	if err := reconciler.Reconcile(ctx, cmd.OperationID); err == nil {
		t.Fatal("expected authorization failure")
	}
	operation, err := store.Get(ctx, cmd.OperationID)
	if err != nil || operation.Status != storage.Applying || gate.mutations != 0 {
		t.Fatalf("operation=%+v mutations=%d err=%v", operation, gate.mutations, err)
	}
	guard.denied = false
	if err := reconciler.Reconcile(ctx, cmd.OperationID); err != nil {
		t.Fatal(err)
	}
	operation, err = store.Get(ctx, cmd.OperationID)
	if err != nil || operation.Status != storage.Applied {
		t.Fatalf("operation=%+v err=%v", operation, err)
	}
}

func TestMissingExecutionGuardFailsClosed(t *testing.T) {
	store, cmd := prepare(t, filepath.Join(t.TempDir(), "node.db"))
	defer store.Close()
	gate := &fakeGate{actual: map[string]profiles.Profile{}}
	if err := (&runtime.Reconciler{Store: store, Gate: gate}).Reconcile(context.Background(), cmd.OperationID); err == nil {
		t.Fatal("expected missing execution guard")
	}
	if gate.mutations != 0 {
		t.Fatalf("mutations=%d", gate.mutations)
	}
}

func assertAppliedAudit(t *testing.T, store *storage.Store, id, stage string) {
	t.Helper()
	events, err := store.Audit(t.Context(), id, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range events {
		if event.Outcome == "Applied" {
			count++
			if event.Stage != stage {
				t.Fatalf("Applied stage = %q, want %q", event.Stage, stage)
			}
		}
	}
	if count != 1 {
		t.Fatalf("Applied events = %d, want 1", count)
	}
}
