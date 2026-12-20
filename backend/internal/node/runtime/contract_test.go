package runtime_test

import (
	"context"
	"errors"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/lab/fakegate"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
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

func TestRuntimePortV1(t *testing.T) {
	for _, mode := range []string{"direct", "unix"} {
		t.Run(mode, func(t *testing.T) { checkRecovery(t, mode) })
	}
}

func serveGate(t *testing.T, gate runtime.Gate, allow func(*net.UnixConn) bool) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "avari-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "gate.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := runtimeport.NewServer(gate, allow)
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Close()
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	})
	return path
}

func checkRecovery(t *testing.T, mode string) {
	dir := t.TempDir()
	store, cmd := prepare(t, filepath.Join(dir, "owner.db"))
	defer store.Close()
	gate, err := fakegate.Open(filepath.Join(dir, "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gate.Close() })
	var port runtime.Gate = gate
	if mode == "unix" {
		port = runtimeport.NewClient(serveGate(t, gate, func(*net.UnixConn) bool { return true }))
	}
	transport := &dropFirstReply{Gate: port}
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

func TestDeniedPeerAndUnknownVersion(t *testing.T) {
	gate := &fakeGate{actual: map[string]profiles.Profile{}}
	cmd := profiles.Profile{ID: "demo", OwnerID: "b", Protocol: "awg", Version: 1}
	denied := runtimeport.NewClient(serveGate(t, gate, nil))
	if err := denied.Ensure(t.Context(), "op", cmd); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected denial: %v", err)
	}
	path := serveGate(t, gate, func(*net.UnixConn) bool { return true })
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr}
	resp, err := client.Post("http://runtime/runtime/v2/ensure", "application/json", strings.NewReader(`{"operation_id":"op","profile":{"ID":"demo","OwnerID":"b","Protocol":"awg","Version":1}}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 404 || gate.mutations != 0 {
		t.Fatalf("status %d mutations %d", resp.StatusCode, gate.mutations)
	}
}

func TestRuntimeIDReuseIsTerminal(t *testing.T) {
	ctx := t.Context()
	g, e := fakegate.Open(filepath.Join(t.TempDir(), "gate.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	path := filepath.Join(t.TempDir(), "node.db")
	db, cmd := prepare(t, path)
	unrelated := profiles.Profile{ID: "other", OwnerID: cmd.OwnerID, Version: 1, Protocol: "awg"}
	if e = g.Ensure(ctx, cmd.OperationID, unrelated); e != nil {
		t.Fatal(e)
	}
	client := runtimeport.NewClient(serveGate(t, g, func(*net.UnixConn) bool { return true }))
	r := runtime.Reconciler{Store: db, Gate: client, Guard: &executionGuard{}}
	block := profiles.Command{OperationID: "block", ProfileID: cmd.ProfileID, OwnerID: cmd.OwnerID, Kind: profiles.Block, ExpectedVersion: 1}
	if _, e = db.Accept(ctx, block); e != nil {
		t.Fatal(e)
	}
	if d, e := db.Decide(ctx, cmd.OwnerID, block.OperationID); e != nil || d.Status != profiles.DecisionAccepted {
		t.Fatal(d, e)
	}
	if e = r.Reconcile(ctx, cmd.OperationID); e != nil {
		t.Fatal(e)
	}
	if status, e := db.OperationStatus(ctx, block.OperationID); e != nil || status != string(storage.Failed) {
		t.Fatal(status, e)
	}
	block.OperationID = "unblock"
	block.Kind = profiles.Unblock
	block.ExpectedVersion = 2
	if _, e = db.Accept(ctx, block); e != nil {
		t.Fatal(e)
	}
	if d, e := db.Decide(ctx, cmd.OwnerID, block.OperationID); e != nil || d.Status != profiles.DecisionConflict {
		t.Fatal(d, e)
	}
	if status, e := db.OperationStatus(ctx, cmd.OperationID); e != nil || status != "Failed" {
		t.Fatalf("status %s, err %v", status, e)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, e = storage.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	r.Store = db
	if e = r.Reconcile(ctx, cmd.OperationID); e != nil {
		t.Fatal(e)
	}
	if jobs, e := db.PendingRuntimeJobs(ctx, 0, 10); e != nil || len(jobs) != 0 {
		t.Fatal(jobs, e)
	}
	if actual, e := g.Observe(ctx, cmd.ProfileID); e != nil || actual != nil {
		t.Fatal(actual, e)
	}
	if actual, e := g.Observe(ctx, "other"); e != nil || actual == nil || *actual != unrelated {
		t.Fatal(actual, e)
	}
}
