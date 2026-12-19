package storage

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestOwnerDecisionPersistsAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "owner.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op-1", ProfileID: "profile-1", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	result, err := store.Decide(ctx, "node-b", cmd.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != DecisionAccepted || result.Profile == nil || result.Profile.Version != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	result, err = store.Decide(ctx, "node-b", cmd.OperationID)
	if err != nil || result.Status != DecisionAccepted || result.Profile == nil || result.Profile.Version != 1 {
		t.Fatalf("retry: %+v, %v", result, err)
	}
	job, err := store.RuntimeJob(ctx, cmd.OperationID)
	if err != nil || job.Profile.Version != 1 || job.Status != JobPending {
		t.Fatalf("job: %+v, %v", job, err)
	}
	operation, err := store.Get(ctx, cmd.OperationID)
	if err != nil || operation.Status != Applying {
		t.Fatalf("operation: %+v, %v", operation, err)
	}
}

func TestOwnerDecisionsSerializeConflictsAcrossConnections(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "owner.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	commands := []profiles.Command{
		{OperationID: "one", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create},
		{OperationID: "two", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create},
	}
	for _, cmd := range commands {
		if _, err := first.Accept(ctx, cmd); err != nil {
			t.Fatal(err)
		}
	}
	results := make(chan Decision, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i, store := range []*Store{first, second} {
		wg.Add(1)
		go func(store *Store, id string) {
			defer wg.Done()
			result, err := store.Decide(ctx, "b", id)
			results <- result
			errs <- err
		}(store, commands[i].OperationID)
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	accepted, conflicts := 0, 0
	for result := range results {
		switch result.Status {
		case DecisionAccepted:
			accepted++
		case DecisionConflict:
			conflicts++
		}
	}
	if accepted != 1 || conflicts != 1 {
		t.Fatalf("accepted=%d conflicts=%d", accepted, conflicts)
	}
}

func TestDecisionRejectsWrongOwnerWithoutChangingOperation(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, "a", "op"); !errors.Is(err, profiles.ErrNotOwner) {
		t.Fatalf("wrong owner: %v", err)
	}
	operation, err := store.Get(ctx, "op")
	if err != nil || operation.Status != AcceptedLocally {
		t.Fatalf("operation changed: %+v, %v", operation, err)
	}
}

func TestDecisionRollsBackWhenRuntimeJobCannotBeSaved(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`CREATE TRIGGER reject_job BEFORE INSERT ON runtime_jobs BEGIN SELECT RAISE(ABORT, 'simulated failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, "b", "op"); err == nil {
		t.Fatal("expected failure")
	}
	for _, table := range []string{"profiles", "decisions", "runtime_jobs"} {
		var count int
		if err := store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("%s contains %d rows after rollback", table, count)
		}
	}
	operation, err := store.Get(ctx, "op")
	if err != nil || operation.Status != AcceptedLocally {
		t.Fatalf("operation after rollback: %+v, %v", operation, err)
	}
	if _, err := store.db.Exec("DROP TRIGGER reject_job"); err != nil {
		t.Fatal(err)
	}
	decision, err := store.Decide(ctx, "b", "op")
	if err != nil || decision.Status != DecisionAccepted {
		t.Fatalf("retry: %+v, %v", decision, err)
	}
}

func TestConflictIsStableAcrossRetry(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	create := profiles.Command{OperationID: "create", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	stale := profiles.Command{OperationID: "stale", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	for _, cmd := range []profiles.Command{create, stale} {
		if _, err := store.Accept(ctx, cmd); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Decide(ctx, "b", "create"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		decision, err := store.Decide(ctx, "b", "stale")
		if err != nil || decision.Status != DecisionConflict || decision.Profile != nil {
			t.Fatalf("conflict: %+v, %v", decision, err)
		}
	}
	if _, err := store.RuntimeJob(ctx, "stale"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unexpected runtime job: %v", err)
	}
	operation, err := store.Get(ctx, "stale")
	if err != nil || operation.Status != Conflict {
		t.Fatalf("operation: %+v, %v", operation, err)
	}
}
