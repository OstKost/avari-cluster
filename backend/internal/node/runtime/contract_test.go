package runtime_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/lab/fakegate"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
)

type dropFirstReply struct {
	runtime.Gate
	writes int
}

var errReplyLost = errors.New("lost runtime reply")

func (g *dropFirstReply) Ensure(ctx context.Context, id string, desired profiles.Profile) error {
	g.writes++
	if err := g.Gate.Ensure(ctx, id, desired); err != nil {
		return err
	}
	if g.writes == 1 {
		return errReplyLost
	}
	return nil
}

func TestRuntimePortV1Draft(t *testing.T) {
	dir := t.TempDir()
	store, cmd := prepare(t, filepath.Join(dir, "owner.db"))
	defer store.Close()
	gate, err := fakegate.Open(filepath.Join(dir, "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	transport := &dropFirstReply{Gate: gate}
	r := runtime.Reconciler{Store: store, Gate: transport, Guard: &executionGuard{}}
	ctx := t.Context()
	if err := r.Reconcile(ctx, cmd.OperationID); !errors.Is(err, errReplyLost) {
		t.Fatalf("expected response loss, got %v", err)
	}
	for _, expected := range []runtime.JobStatus{runtime.JobPending, runtime.JobApplied, runtime.JobApplied} {
		job, err := store.RuntimeJob(ctx, cmd.OperationID)
		if err != nil || job.Status != expected {
			t.Fatalf("want %s, got %+v: %v", expected, job, err)
		}
		actual, err := gate.Observe(ctx, cmd.ProfileID)
		if err != nil || actual == nil || *actual != job.Profile {
			t.Fatalf("unexpected observation: %v, %v", actual, err)
		}
		if transport.writes != 1 {
			t.Fatalf("unexpected writes: %d", transport.writes)
		}
		if err := r.Reconcile(ctx, cmd.OperationID); err != nil {
			t.Fatal(err)
		}
	}
}
