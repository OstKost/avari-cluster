package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestAcceptanceSurvivesRestartAndDeduplicates(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "node.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op-1", ProfileID: "p-1", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	created, err := store.Accept(ctx, cmd)
	if err != nil || !created {
		t.Fatalf("first accept: created=%v err=%v", created, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	created, err = store.Accept(ctx, cmd)
	if err != nil || created {
		t.Fatalf("repeated accept: created=%v err=%v", created, err)
	}
	got, err := store.Get(ctx, cmd.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Command != cmd || got.Status != AcceptedLocally {
		t.Fatalf("unexpected operation: %+v", got)
	}
	cmd.ProfileID = "other"
	if _, err := store.Accept(ctx, cmd); !errors.Is(err, ErrOperationIDReuse) {
		t.Fatalf("expected operation ID reuse error, got %v", err)
	}
}

func TestConcurrentAcceptanceIsIdempotent(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmd := profiles.Command{OperationID: "op-1", ProfileID: "p-1", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	const workers = 24
	var wg sync.WaitGroup
	results := make(chan bool, workers)
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			created, err := store.Accept(context.Background(), cmd)
			results <- created
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	for created := range results {
		if created {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one accepted command, got %d", count)
	}
}

func TestInvalidAcceptanceDoesNotPersist(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmd := profiles.Command{OperationID: "op-1", ProfileID: "p-1", OwnerID: "node-b", Kind: profiles.Create}
	if _, err := store.Accept(context.Background(), cmd); !errors.Is(err, profiles.ErrInvalid) {
		t.Fatalf("expected invalid command, got %v", err)
	}
	if _, err := store.Get(context.Background(), cmd.OperationID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid operation persisted: %v", err)
	}
}

func TestAcceptanceAcrossStoreInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node with spaces.db")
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
	cmd := profiles.Command{OperationID: "op-1", ProfileID: "p-1", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	var wg sync.WaitGroup
	created := make(chan bool, 2)
	errs := make(chan error, 2)
	for _, store := range []*Store{first, second} {
		wg.Add(1)
		go func(store *Store) {
			defer wg.Done()
			inserted, err := store.Accept(context.Background(), cmd)
			created <- inserted
			errs <- err
		}(store)
	}
	wg.Wait()
	close(created)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	for inserted := range created {
		if inserted {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one accepted command, got %d", count)
	}
}

func TestOpenRejectsNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("PRAGMA user_version = 10"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if reopened, err := Open(path); err == nil {
		reopened.Close()
		t.Fatal("expected newer schema to be rejected")
	}
}

func TestMigrationFromVersionOnePreservesAcceptedOperations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE operations (operation_id TEXT PRIMARY KEY NOT NULL, command_json TEXT NOT NULL, status TEXT NOT NULL CHECK(status = 'AcceptedLocally'));
		INSERT INTO operations VALUES ('old-op', '{"OperationID":"old-op","ProfileID":"p","OwnerID":"b","Protocol":"awg","ExpectedVersion":0,"Kind":"create"}', 'AcceptedLocally');
		PRAGMA user_version = 1`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	decision, err := store.Decide(context.Background(), "b", "old-op")
	if err != nil || decision.Status != DecisionAccepted {
		t.Fatalf("migrated decision: %+v, %v", decision, err)
	}
}
