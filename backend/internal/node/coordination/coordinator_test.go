package coordination_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/lab/fakegate"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/coordination"
	"github.com/OstKost/avari-cluster/backend/internal/node/ownerresult"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type allow struct{}

func (allow) Verify(_ context.Context, cmd profiles.Command, envelope []byte) error {
	if string(envelope) != "signed:"+cmd.OperationID {
		return errors.New("denied")
	}
	return nil
}

type peer struct {
	store     *storage.Store
	offline   bool
	publisher *ownerresult.Publisher
}

func (p *peer) ListSignedEvents(context.Context, int64, int) ([]trust.SignedEvent, error) {
	if p.offline {
		return nil, errors.New("offline")
	}
	return nil, nil
}
func (p *peer) ListPending(ctx context.Context, owner string, after int64, limit int) ([]commands.PendingCommand, error) {
	if p.offline {
		return nil, errors.New("offline")
	}
	return p.store.ListPending(ctx, owner, after, limit)
}
func (p *peer) GetOwnerResult(ctx context.Context, _ string, operationID string) (string, error) {
	if p.offline {
		return "", errors.New("offline")
	}
	if p.publisher == nil {
		return "", ownerresult.ErrNotReady
	}
	return p.publisher.Get(ctx, operationID)
}

type trustSink struct{}

func (trustSink) ApplySigned(context.Context, string) error { return nil }

type resultSink struct{}

func (resultSink) Import(context.Context, string, string, string) error { return nil }

type runner struct{ calls int }

func (r *runner) RunBatch(context.Context, int64, int) (int64, error) { r.calls++; return 0, nil }

func TestCoordinatorRetriesAfterPeerRestarts(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	a, err := storage.Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := storage.Open(filepath.Join(dir, "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	sa, err := commands.New("a", a, allow{})
	if err != nil {
		t.Fatal(err)
	}
	sb, err := commands.New("b", b, allow{})
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := sa.Submit(ctx, cmd, []byte("signed:op")); err != nil {
		t.Fatal(err)
	}
	remote := &peer{store: a, offline: true}
	jobs := &runner{}
	coordinator, err := coordination.New("b", b, sb, trustSink{}, resultSink{}, jobs, []coordination.Peer{{ID: "a", Client: remote}}, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := coordinator.RunOnce(ctx); err == nil {
		t.Fatal("expected offline error")
	}
	if jobs.calls != 1 {
		t.Fatalf("local runtime skipped: %d", jobs.calls)
	}
	remote.offline = false
	if err := coordinator.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	op, err := b.Get(ctx, "op")
	if err != nil || op.Status != storage.Applying {
		t.Fatalf("op=%+v err=%v", op, err)
	}
}

type signingKeys struct{ pub ed25519.PublicKey }

func (k signingKeys) ResolveOwner(_ context.Context, id string) (ed25519.PublicKey, error) {
	if id != "b" {
		return nil, errors.New("unknown node")
	}
	return k.pub, nil
}

func TestCoordinatorsCompleteSignedResultAfterOutage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	a, err := storage.Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := storage.Open(filepath.Join(dir, "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	serviceA, err := commands.New("a", a, allow{})
	if err != nil {
		t.Fatal(err)
	}
	serviceB, err := commands.New("b", b, allow{})
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publisher, err := ownerresult.NewPublisher("cluster", "b", priv, b)
	if err != nil {
		t.Fatal(err)
	}
	receiverA, err := ownerresult.NewReceiver("cluster", signingKeys{pub}, a)
	if err != nil {
		t.Fatal(err)
	}
	receiverB, err := ownerresult.NewReceiver("cluster", signingKeys{pub}, b)
	if err != nil {
		t.Fatal(err)
	}
	gateA, err := fakegate.Open(filepath.Join(dir, "gate-a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer gateA.Close()
	gateB, err := fakegate.Open(filepath.Join(dir, "gate-b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer gateB.Close()
	workerA := &runtime.Worker{Store: a, Reconciler: &runtime.Reconciler{Store: a, Gate: gateA, Guard: serviceA}}
	workerB := &runtime.Worker{Store: b, Reconciler: &runtime.Reconciler{Store: b, Gate: gateB, Guard: serviceB}}
	remoteA := &peer{store: a}
	remoteB := &peer{store: b, publisher: publisher, offline: true}
	coordinatorA, err := coordination.New("a", a, serviceA, trustSink{}, receiverA, workerA, []coordination.Peer{{ID: "b", Client: remoteB}}, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	coordinatorB, err := coordination.New("b", b, serviceB, trustSink{}, receiverB, workerB, []coordination.Peer{{ID: "a", Client: remoteA}}, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := serviceA.Submit(ctx, cmd, []byte("signed:op")); err != nil {
		t.Fatal(err)
	}
	if err := coordinatorA.RunOnce(ctx); err == nil {
		t.Fatal("expected offline peer")
	}
	op, err := a.Get(ctx, "op")
	if err != nil || op.Status != storage.AcceptedLocally {
		t.Fatalf("pending=%+v err=%v", op, err)
	}
	remoteB.offline = false
	if err := coordinatorB.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := coordinatorA.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	op, err = a.Get(ctx, "op")
	if err != nil || op.Status != storage.Applied {
		t.Fatalf("result=%+v err=%v", op, err)
	}
}

type slowPeer struct{}

func (slowPeer) ListSignedEvents(ctx context.Context, _ int64, _ int) ([]trust.SignedEvent, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (slowPeer) ListPending(context.Context, string, int64, int) ([]commands.PendingCommand, error) {
	return nil, nil
}
func (slowPeer) GetOwnerResult(context.Context, string, string) (string, error) { return "", nil }

func TestSlowPeerDoesNotPreventLocalWork(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err := commands.New("b", store, allow{})
	if err != nil {
		t.Fatal(err)
	}
	jobs := &runner{}
	c, err := coordination.New("b", store, service, trustSink{}, resultSink{}, jobs, []coordination.Peer{{ID: "a", Client: slowPeer{}}}, 10, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.RunOnce(context.Background()); err == nil {
		t.Fatal("expected timeout")
	}
	if jobs.calls != 1 {
		t.Fatalf("local runtime skipped: %d", jobs.calls)
	}
}

func TestUnreadyOwnerResultIsRetriedWithoutFailure(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	local, err := storage.Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	remoteStore, err := storage.Open(filepath.Join(dir, "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer remoteStore.Close()
	service, err := commands.New("a", local, allow{})
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := service.Submit(ctx, cmd, []byte("signed:op")); err != nil {
		t.Fatal(err)
	}
	jobs := &runner{}
	coordinator, err := coordination.New("a", local, service, trustSink{}, resultSink{}, jobs, []coordination.Peer{{ID: "b", Client: &peer{store: remoteStore}}}, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := coordinator.RunOnce(ctx); err != nil {
		t.Fatalf("unready owner result should remain pending: %v", err)
	}
	op, err := local.Get(ctx, "op")
	if err != nil || op.Status != storage.AcceptedLocally {
		t.Fatalf("operation=%+v err=%v", op, err)
	}
}

func TestLocalOwnerProcessesCommandWithoutPeers(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := storage.Open(filepath.Join(dir, "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err := commands.New("b", store, allow{})
	if err != nil {
		t.Fatal(err)
	}
	gate, err := fakegate.Open(filepath.Join(dir, "gate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	worker := &runtime.Worker{Store: store, Reconciler: &runtime.Reconciler{Store: store, Gate: gate, Guard: service}}
	c, err := coordination.New("b", store, service, trustSink{}, resultSink{}, worker, nil, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := service.Submit(ctx, cmd, []byte("signed:op")); err != nil {
		t.Fatal(err)
	}
	if err := c.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	op, err := store.Get(ctx, "op")
	if err != nil || op.Status != storage.Applied {
		t.Fatalf("op=%+v err=%v", op, err)
	}
}
