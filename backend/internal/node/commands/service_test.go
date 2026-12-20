package commands_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

type actorAuthorizer struct {
	actor       [32]byte
	actorErr    error
	verifyErr   error
	actorCalls  int
	verifyCalls int
}

func (a *actorAuthorizer) Verify(_ context.Context, _ profiles.Command, _ []byte) error {
	a.verifyCalls++
	return a.verifyErr
}

func (a *actorAuthorizer) VerifyActor(_ context.Context, _ profiles.Command, _ []byte) ([32]byte, error) {
	a.actorCalls++
	return a.actor, a.actorErr
}

func TestAdmissionAuditUsesVerifiedActorWithoutFallback(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	actor := sha256.Sum256([]byte("subject-a"))
	auth := &actorAuthorizer{actor: actor}
	service, err := commands.New("b", store, auth)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	created, err := service.Submit(ctx, cmd, []byte("signed"))
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if auth.actorCalls != 1 || auth.verifyCalls != 0 {
		t.Fatalf("actor calls=%d verify calls=%d", auth.actorCalls, auth.verifyCalls)
	}
	events, err := store.Audit(ctx, cmd.OperationID, 0, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	if events[0].Stage != "admission" || events[0].Outcome != string(storage.AcceptedLocally) || events[0].Actor != hex.EncodeToString(actor[:]) {
		t.Fatalf("admission audit=%+v", events[0])
	}

	auth.actorErr = errDenied
	auth.verifyErr = nil
	auth.actorCalls, auth.verifyCalls = 0, 0
	other := cmd
	other.OperationID = "op2"
	if _, err := service.Submit(ctx, other, []byte("signed")); !errors.Is(err, errDenied) || !errors.Is(err, commands.ErrAuthorization) {
		t.Fatalf("actor verification failure: %v", err)
	}
	if auth.actorCalls != 1 || auth.verifyCalls != 0 {
		t.Fatalf("fallback verification: actor calls=%d verify calls=%d", auth.actorCalls, auth.verifyCalls)
	}
	if _, err := store.Get(ctx, other.OperationID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("failed verification accepted operation: %v", err)
	}
	events, err = store.Audit(ctx, other.OperationID, 0, 10)
	if err != nil || len(events) != 1 || events[0].Outcome != "Denied" || events[0].Actor != "" {
		t.Fatalf("invalid denial audit: %+v err=%v", events, err)
	}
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

func TestAuditAuthorizationDenials(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	auth := &authorizer{}
	service, err := commands.New("b", store, auth)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	submit := func() error {
		_, err := service.Submit(ctx, cmd, []byte("signed:op"))
		return err
	}
	check := func(stage string, err error) {
		t.Helper()
		if !errors.Is(err, errDenied) {
			t.Fatalf("%s: %v", stage, err)
		}
		rows, err := store.Audit(ctx, "op", 0, 10)
		if err != nil || len(rows) == 0 {
			t.Fatalf("%s audit: %v %v", stage, rows, err)
		}
		last := rows[len(rows)-1]
		if last.Stage != stage || last.Outcome != "Denied" || last.Actor != "" {
			t.Fatalf("%s: %+v", stage, last)
		}
	}
	check("admission", submit())
	auth.allow = true
	if err := submit(); err != nil {
		t.Fatal(err)
	}
	events, err := store.Audit(ctx, "op", 0, 10)
	if err != nil || len(events) != 2 || events[1].Outcome != string(storage.AcceptedLocally) || events[1].Actor != "" {
		t.Fatalf("legacy admission must remain unattributed: %+v err=%v", events, err)
	}
	auth.allow = false
	_, err = service.Decide(ctx, "op")
	check("decision", err)
	auth.allow = true
	if _, err := service.Decide(ctx, "op"); err != nil {
		t.Fatal(err)
	}
	auth.allow = false
	check("runtime", service.AuthorizeExecution(ctx, "op"))
}

func TestAuditReuseAndWrongOwner(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	auth := &actorAuthorizer{actor: sha256.Sum256([]byte("actor"))}
	service, err := commands.New("a", db, auth)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Kind: profiles.Create, Protocol: "awg"}
	envelope := []byte("synthetic-envelope")
	for _, first := range []bool{true, false} {
		created, err := service.Submit(ctx, cmd, envelope)
		if err != nil || created != first {
			t.Fatal(created, err)
		}
	}
	other := cmd
	other.ProfileID = "other"
	if _, err := service.Submit(ctx, other, envelope); !errors.Is(err, profiles.ErrOperationIDReuse) {
		t.Fatal(err)
	}
	if _, err := service.Submit(ctx, cmd, []byte("different")); !errors.Is(err, profiles.ErrEnvelopeMismatch) {
		t.Fatal(err)
	}
	if _, err := service.Decide(ctx, "op"); !errors.Is(err, profiles.ErrNotOwner) {
		t.Fatal(err)
	}
	if err := service.AuthorizeExecution(ctx, "op"); !errors.Is(err, profiles.ErrNotOwner) {
		t.Fatal(err)
	}
	rows, err := db.Audit(ctx, "op", 0, 10)
	want := []string{"admission/AcceptedLocally", "admission/Reuse", "admission/Reuse", "decision/NotOwner", "runtime/NotOwner"}
	if err != nil || len(rows) != len(want) {
		t.Fatal(rows, err)
	}
	for i, event := range rows {
		if event.Stage+"/"+event.Outcome != want[i] {
			t.Fatalf("%d: %+v", i, event)
		}
	}
	if rows[1].Profile == rows[0].Profile || rows[2].Profile != rows[0].Profile {
		t.Fatal("wrong attempted profile")
	}
	saved, raw, err := db.SignedCommand(ctx, "op")
	if err != nil || saved != cmd || string(raw) != string(envelope) {
		t.Fatal("original command changed", err)
	}
}
