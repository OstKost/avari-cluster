// avari-lab runs a self-contained two-node scenario with synthetic data.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/OstKost/avari-cluster/backend/internal/lab/fakegate"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

var errSimulatedResponseLoss = errors.New("simulated lost response")

// syntheticGuard is confined to this local simulation.
type syntheticGuard struct{}

func (syntheticGuard) AuthorizeExecution(context.Context, string) error { return nil }

type loseResponseOnce struct {
	*fakegate.Gate
	lost bool
}

func (g *loseResponseOnce) Ensure(ctx context.Context, operationID string, desired profiles.Profile) error {
	if err := g.Gate.Ensure(ctx, operationID, desired); err != nil {
		return err
	}
	if !g.lost {
		g.lost = true
		return errSimulatedResponseLoss
	}
	return nil
}

func main() {
	if err := run(context.Background(), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, out io.Writer) error {
	dir, err := os.MkdirTemp("", "avari-lab-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	aPath, bPath, gatePath := filepath.Join(dir, "a.db"), filepath.Join(dir, "b.db"), filepath.Join(dir, "fake-gate.db")
	a, err := storage.Open(aPath)
	if err != nil {
		return err
	}
	defer func() {
		if a != nil {
			a.Close()
		}
	}()
	command := profiles.Command{OperationID: "demo-create", ProfileID: "demo-profile", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	if _, err := a.Accept(ctx, command); err != nil {
		return err
	}
	pending, err := a.Get(ctx, command.OperationID)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Node A: %s, Owner B недоступен\n", pending.Status)
	if err := a.Close(); err != nil {
		return err
	}
	a = nil
	a, err = storage.Open(aPath)
	if err != nil {
		return err
	}
	pending, err = a.Get(ctx, command.OperationID)
	if err != nil {
		return err
	}
	if pending.Status != storage.AcceptedLocally {
		return fmt.Errorf("unexpected state after restart: %s", pending.Status)
	}
	b, err := storage.Open(bPath)
	if err != nil {
		return err
	}
	defer func() {
		if b != nil {
			b.Close()
		}
	}()
	if _, err := b.Accept(ctx, pending.Command); err != nil {
		return err
	}
	decision, err := b.Decide(ctx, "node-b", command.OperationID)
	if err != nil {
		return err
	}
	if decision.Status != storage.DecisionAccepted || decision.Profile == nil {
		return errors.New("owner did not accept profile")
	}
	if err := a.ImportDecision(ctx, "node-b", command.OperationID, decision); err != nil {
		return err
	}
	gate, err := fakegate.Open(gatePath)
	if err != nil {
		return err
	}
	defer func() {
		if gate != nil {
			gate.Close()
		}
	}()
	failing := &loseResponseOnce{Gate: gate}
	reconciler := runtime.Reconciler{Store: b, Gate: failing, Guard: syntheticGuard{}}
	if err := reconciler.Reconcile(ctx, command.OperationID); !errors.Is(err, errSimulatedResponseLoss) {
		return fmt.Errorf("expected simulated response loss, got: %v", err)
	}
	fmt.Fprintln(out, "FakeGate: состояние сохранено, ответ потерян")
	if err := b.Close(); err != nil {
		return err
	}
	b = nil
	if err := gate.Close(); err != nil {
		return err
	}
	gate = nil
	b, err = storage.Open(bPath)
	if err != nil {
		return err
	}
	gate, err = fakegate.Open(gatePath)
	if err != nil {
		return err
	}
	reconciler.Store = b
	reconciler.Gate = gate
	if err := reconciler.Reconcile(ctx, command.OperationID); err != nil {
		return err
	}
	observation, err := gate.Observe(ctx, command.ProfileID)
	if err != nil {
		return err
	}
	if observation == nil {
		return errors.New("fake runtime has no profile")
	}
	if err := a.ImportRuntimeConfirmation(ctx, "node-b", command.OperationID, *observation); err != nil {
		return err
	}
	if err := a.ImportRuntimeConfirmation(ctx, "node-b", command.OperationID, *observation); err != nil {
		return err
	}
	if created, err := b.Accept(ctx, command); err != nil || created {
		return fmt.Errorf("retry was not idempotent: created=%v error=%v", created, err)
	}
	final, err := a.Get(ctx, command.OperationID)
	if err != nil {
		return err
	}
	if final.Status != storage.Applied {
		return fmt.Errorf("unexpected final state: %s", final.Status)
	}
	fmt.Fprintf(out, "Node A: %s, версия профиля %d; повтор безопасен\n", final.Status, observation.Version)
	if err := demonstrateRevoke(ctx, out, a, b, gate, *observation); err != nil {
		return fmt.Errorf("revoke: %w", err)
	}
	fmt.Fprintln(out, "Сценарий использует синтетические данные и FakeGate")
	return nil
}

func demonstrateRevoke(ctx context.Context, out io.Writer, receiver, owner *storage.Store, gate *fakegate.Gate, active profiles.Profile) error {
	cmd := profiles.Command{
		OperationID: "demo-revoke", ProfileID: active.ID, OwnerID: active.OwnerID,
		Kind: profiles.Revoke, ExpectedVersion: active.Version,
	}
	checkStage := func(expected storage.Status, profile profiles.Profile) error {
		op, err := receiver.Get(ctx, cmd.OperationID)
		if err != nil {
			return err
		}
		actual, err := gate.Observe(ctx, cmd.ProfileID)
		if err != nil {
			return err
		}
		if op.Status != expected || actual == nil || *actual != profile {
			return fmt.Errorf("expected %s at version %d, got %s with runtime %v", expected, profile.Version, op.Status, actual)
		}
		fmt.Fprintf(out, "%s: %s, revoked=%t, версия %d\n", cmd.OperationID, op.Status, actual.Revoked, actual.Version)
		return nil
	}
	// Withhold delivery while the Owner is unreachable.
	if _, err := receiver.Accept(ctx, cmd); err != nil {
		return err
	}
	if err := checkStage(storage.AcceptedLocally, active); err != nil {
		return err
	}
	if _, err := owner.Accept(ctx, cmd); err != nil {
		return err
	}
	decision, err := owner.Decide(ctx, cmd.OwnerID, cmd.OperationID)
	if err != nil {
		return err
	}
	if decision.Status != storage.DecisionAccepted || decision.Profile == nil {
		return errors.New("owner declined revocation")
	}
	if err := receiver.ImportDecision(ctx, cmd.OwnerID, cmd.OperationID, decision); err != nil {
		return err
	}
	if err := checkStage(storage.Applying, active); err != nil {
		return err
	}
	reconciler := runtime.Reconciler{Store: owner, Gate: gate, Guard: syntheticGuard{}}
	if err := reconciler.Reconcile(ctx, cmd.OperationID); err != nil {
		return err
	}
	actual, err := gate.Observe(ctx, cmd.ProfileID)
	if err != nil {
		return err
	}
	revoked := active
	revoked.Revoked = true
	revoked.Version++
	if actual == nil || *actual != revoked {
		return errors.New("runtime did not confirm revocation")
	}
	confirmed, err := owner.Get(ctx, cmd.OperationID)
	if err != nil {
		return err
	}
	if confirmed.Status != storage.Applied {
		return fmt.Errorf("unexpected owner revoke status: %s", confirmed.Status)
	}
	if err := receiver.ImportRuntimeConfirmation(ctx, cmd.OwnerID, cmd.OperationID, *actual); err != nil {
		return err
	}
	return checkStage(storage.Applied, revoked)
}
