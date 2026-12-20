package coordination_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/lab/fakegate"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/coordination"
	"github.com/OstKost/avari-cluster/backend/internal/node/ownerresult"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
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
	coordinatorA, err := coordination.New("a", a, serviceA, trustSink{}, receiverA, workerA, []coordination.Peer{{ID: "b", Client: struct {
		*peer
		ownerresult.SnapshotClient
	}{remoteB, publisher}}}, 10, time.Second)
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
	if v, err := a.Confirmed(ctx, "b", cmd.ProfileID); err != nil || v.Version != 1 {
		t.Fatal(v, err)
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
	c, err := coordination.New("b", store, localOnlyReceiver{service}, trustSink{}, resultSink{}, worker, nil, 10, time.Second)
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

type localOnlyReceiver struct{ *commands.Service }

func (localOnlyReceiver) Submit(context.Context, profiles.Command, []byte) (bool, error) {
	return false, errors.New("unexpected second submission of a durable local command")
}

type localAuth struct{ blocked bool }

func (a *localAuth) Verify(ctx context.Context, cmd profiles.Command, envelope []byte) error {
	if a.blocked && cmd.OperationID == "op" {
		return errors.New("grant unavailable")
	}
	return allow{}.Verify(ctx, cmd, envelope)
}
func (*localAuth) AuthorizeOperation(context.Context, *http.Request, string) error { return nil }

func TestLocalOwnerHTTPRecoveryWithOfflinePeer(t *testing.T) {
	dir := t.TempDir()
	auth := &localAuth{}
	open := func() (*storage.Store, *commands.Service, http.Handler) {
		t.Helper()
		store, err := storage.Open(filepath.Join(dir, "node.db"))
		if err != nil {
			t.Fatal(err)
		}
		service, err := commands.New("b", store, auth)
		if err != nil {
			t.Fatal(err)
		}
		h, err := httpapi.New(service, store, auth)
		if err != nil {
			t.Fatal(err)
		}
		return store, service, h
	}
	initial, _, api := open()
	for _, body := range []string{
		`{"operation_id":"op","profile_id":"p","owner_id":"b","protocol":"awg","envelope":"c2lnbmVkOm9w"}`,
		`{"operation_id":"ok","profile_id":"q","owner_id":"b","protocol":"awg","envelope":"c2lnbmVkOm9r"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != http.StatusAccepted {
			t.Fatalf("post=%d %s", w.Code, w.Body.String())
		}
	}
	if err := initial.Close(); err != nil {
		t.Fatal(err)
	}
	store, service, api := open()
	defer store.Close()
	gate, err := fakegate.Open(filepath.Join(dir, "gate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	worker := &runtime.Worker{Store: store, Reconciler: &runtime.Reconciler{Store: store, Gate: gate, Guard: service}}
	c, err := coordination.New("b", store, service, trustSink{}, resultSink{}, worker, []coordination.Peer{{ID: "a", Client: &peer{offline: true}}}, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	check := func(id, status string) {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/operations/"+id, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"`+status+`"`) {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body.String())
		}
	}
	auth.blocked = true
	tick := func() {
		t.Helper()
		err := c.RunOnce(context.Background())
		if err == nil || !strings.Contains(err.Error(), "offline") {
			t.Fatalf("expected offline peer, got %v", err)
		}
		if auth.blocked != strings.Contains(err.Error(), "grant unavailable") {
			t.Fatalf("unexpected authorization result: %v", err)
		}
	}
	tick()
	check("op", "AcceptedLocally")
	check("ok", "Applied")
	auth.blocked = false
	tick() // Finish the first scan.
	tick()
	check("op", "Applied")
}

type backlogPeer struct {
	*peer
	total int64
}

func (p backlogPeer) ListSignedEvents(ctx context.Context, after int64, limit int) ([]trust.SignedEvent, error) {
	if after >= p.total {
		return nil, nil
	}
	token := "issue"
	if after+1 == p.total {
		token = "revoke"
	}
	return []trust.SignedEvent{{Cursor: after + 1, Envelope: token}}, nil
}

type revocations struct{ revoked bool }

func (r *revocations) ApplySigned(_ context.Context, token string) error {
	if token == "revoke" {
		r.revoked = true
	}
	return nil
}
func (r *revocations) Verify(ctx context.Context, cmd profiles.Command, envelope []byte) error {
	if r.revoked {
		return errors.New("revoked")
	}
	return allow{}.Verify(ctx, cmd, envelope)
}

func TestTrustBacklogBeforeCommandDelivery(t *testing.T) {
	for _, pages := range []int64{2, 9} {
		ctx := context.Background()
		check := func(e error) {
			t.Helper()
			if e != nil {
				t.Fatal(e)
			}
		}
		dir := t.TempDir()
		a, e := storage.Open(filepath.Join(dir, "a.db"))
		check(e)
		t.Cleanup(func() { a.Close() })
		b, e := storage.Open(filepath.Join(dir, "b.db"))
		check(e)
		t.Cleanup(func() { b.Close() })
		cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
		_, e = a.AcceptSigned(ctx, cmd, []byte("signed:op"))
		check(e)
		state := &revocations{}
		svc, e := commands.New("b", b, state)
		check(e)
		c, e := coordination.New("b", b, svc, state, resultSink{}, &runner{}, []coordination.Peer{{ID: "a", Client: backlogPeer{&peer{store: a}, pages}}}, 1, time.Second)
		check(e)
		for i := int64(0); i <= pages; i++ {
			e = c.RunOnce(ctx)
			if e != nil && !errors.Is(e, commands.ErrAuthorization) {
				t.Fatal(e)
			}
			if _, e = b.Get(ctx, "op"); !errors.Is(e, storage.ErrNotFound) {
				t.Fatalf("command admitted before revocation on page %d", pages)
			}
			if state.revoked {
				break
			}
		}
		if !state.revoked {
			t.Fatal("did not reach revocation")
		}
	}
}

// An ordinary command may run while a remote revocation is unknown. As soon
// as it arrives it must precede local decisions, other peers and runtime work.
func TestFifthPageRevocationBeforeLocalAndOtherPeer(t *testing.T) {
	ctx := context.Background()
	open := func() *storage.Store {
		db, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	local, other, source := open(), open(), open()
	state := &revocations{}
	svc, err := commands.New("b", local, state)
	if err != nil {
		t.Fatal(err)
	}
	worker := &recordRuntimeTrust{state: state}
	c, err := coordination.New("b", local, svc, state, resultSink{}, worker, []coordination.Peer{{ID: "c", Client: &peer{store: other}}, {ID: "a", Client: backlogPeer{&peer{store: source}, 5}}}, 1, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if state.revoked || len(worker.observed) != 1 || worker.observed[0] {
		t.Fatal("unexpected revocation or stalled local runtime on partial scan")
	}
	for id, db := range map[string]*storage.Store{"local": local, "forwarded": other} {
		cmd := profiles.Command{OperationID: id, ProfileID: id, OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
		if _, err := db.AcceptSigned(ctx, cmd, []byte("signed:"+id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.RunOnce(ctx); !errors.Is(err, commands.ErrAuthorization) {
		t.Fatalf("expected denial: %v", err)
	}
	if len(worker.observed) != 2 || !worker.observed[1] {
		t.Fatal("runtime preceded received revocation")
	}
	if op, err := local.Get(ctx, "local"); err != nil || op.Status != storage.AcceptedLocally {
		t.Fatalf("local decision before revoke: %v %v", op.Status, err)
	}
	if _, err := local.Get(ctx, "forwarded"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("forwarded command admitted: %v", err)
	}
}

type recordRuntimeTrust struct {
	state    *revocations
	observed []bool
}

func (r *recordRuntimeTrust) RunBatch(context.Context, int64, int) (int64, error) {
	r.observed = append(r.observed, r.state.revoked)
	return 0, nil
}
