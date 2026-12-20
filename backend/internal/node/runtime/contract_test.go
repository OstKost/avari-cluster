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

type conflictGate struct{ runtime.Gate }

func (conflictGate) Ensure(context.Context, string, profiles.Profile) error {
	return profiles.ErrOperationIDReuse
}
func (conflictGate) Protocols() []string { return []string{"awg"} }

func TestRuntimePortMutationConflict(t *testing.T) {
	c := runtimeport.NewClient(serveGate(t, conflictGate{}, func(*net.UnixConn) bool { return true }))
	p := profiles.Profile{ID: "p", OwnerID: "a", Version: 1, Protocol: "awg"}
	if err := c.Ensure(t.Context(), "op", p); !errors.Is(err, profiles.ErrOperationIDReuse) {
		t.Fatalf("lost mutation conflict: %v", err)
	}
}

func TestRuntimePortCapabilities(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		c := runtimeport.NewClient(serveGate(t, conflictGate{}, func(*net.UnixConn) bool { return allowed }))
		caps, err := c.Capabilities(t.Context())
		if !allowed {
			if err == nil {
				t.Fatal("unapproved peer received capabilities")
			}
			continue
		}
		if err != nil || caps.Version != 1 || caps.Export || len(caps.Protocols) != 1 || caps.Protocols[0] != "awg" {
			t.Fatalf("caps=%+v err=%v", caps, err)
		}
	}
}
