package commands_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

var errDenied = errors.New("denied")

type authorizer struct {
	allow bool
	calls int
}

func (a *authorizer) Verify(_ context.Context, cmd profiles.Command, envelope []byte) error {
	a.calls++
	if !a.allow || string(envelope) != "signed:"+cmd.OperationID {
		return errDenied
	}
	return nil
}

func TestSignedCommandIsReauthorizedAfterRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "node.db")
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	auth := &authorizer{allow: true}
	service, err := commands.New("b", store, auth)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := service.Submit(ctx, cmd, []byte("signed:op")); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err = commands.New("b", store, auth)
	if err != nil {
		t.Fatal(err)
	}
	auth.allow = false
	if _, err := service.Decide(ctx, "op"); !errors.Is(err, errDenied) {
		t.Fatalf("authorization: %v", err)
	}
	op, err := store.Get(ctx, "op")
	if err != nil || op.Status != storage.AcceptedLocally {
		t.Fatalf("operation=%+v err=%v", op, err)
	}
	auth.allow = true
	decision, err := service.Decide(ctx, "op")
	if err != nil || decision.Status != profiles.DecisionAccepted {
		t.Fatalf("decision=%+v err=%v", decision, err)
	}
	if auth.calls != 3 {
		t.Fatalf("verification calls=%d", auth.calls)
	}
}

func TestUnauthorizedAndUnsignedCommandsCannotBeApplied(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := commands.New("b", store, nil); err == nil {
		t.Fatal("expected missing authorizer error")
	}
	auth := &authorizer{allow: false}
	service, err := commands.New("b", store, auth)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := service.Submit(ctx, cmd, []byte("signed:op")); !errors.Is(err, errDenied) {
		t.Fatalf("unauthorized: %v", err)
	}
	if _, err := store.Get(ctx, "op"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unexpected operation: %v", err)
	}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	auth.allow = true
	if _, err := service.Decide(ctx, "op"); !errors.Is(err, storage.ErrMissingEnvelope) {
		t.Fatalf("unsigned decision: %v", err)
	}
}

type memoryGate struct {
	actual    *profiles.Profile
	mutations int
}

func (g *memoryGate) Observe(_ context.Context, _ string) (*profiles.Profile, error) {
	return g.actual, nil
}
func (g *memoryGate) Ensure(_ context.Context, _ string, desired profiles.Profile) error {
	g.actual = &desired
	g.mutations++
	return nil
}

func TestRevokedAuthorizationStopsPendingRuntimeMutation(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	auth := &authorizer{allow: true}
	service, err := commands.New("b", store, auth)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := service.Submit(ctx, cmd, []byte("signed:op")); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Decide(ctx, cmd.OperationID); err != nil {
		t.Fatal(err)
	}
	gate := &memoryGate{}
	reconciler := runtime.Reconciler{Store: store, Gate: gate, Guard: service}
	auth.allow = false
	if err := reconciler.Reconcile(ctx, cmd.OperationID); !errors.Is(err, errDenied) {
		t.Fatalf("revocation: %v", err)
	}
	op, err := store.Get(ctx, cmd.OperationID)
	if err != nil || op.Status != storage.Applying || gate.mutations != 0 {
		t.Fatalf("operation=%+v mutations=%d err=%v", op, gate.mutations, err)
	}
	auth.allow = true
	if err := reconciler.Reconcile(ctx, cmd.OperationID); err != nil {
		t.Fatal(err)
	}
	op, err = store.Get(ctx, cmd.OperationID)
	if err != nil || op.Status != storage.Applied || gate.mutations != 1 {
		t.Fatalf("operation=%+v mutations=%d err=%v", op, gate.mutations, err)
	}
}
