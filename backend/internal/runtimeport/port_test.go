package runtimeport

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type reply func(http.ResponseWriter)

func (f reply) RoundTrip(*http.Request) (*http.Response, error) {
	r := httptest.NewRecorder()
	f(r)
	return r.Result(), nil
}

func TestAmbiguousConflictIsNotTerminal(t *testing.T) {
	for _, markers := range [][]string{nil, {"other"}, {"mutation_id_reuse", "other"}} {
		c := Client{http: &http.Client{Transport: reply(func(w http.ResponseWriter) {
			for _, marker := range markers {
				w.Header().Add("X-Avari-Error", marker)
			}
			w.WriteHeader(http.StatusConflict)
		})}}
		if err := c.Ensure(t.Context(), "op", profiles.Profile{}); err == nil || errors.Is(err, profiles.ErrOperationIDReuse) {
			t.Errorf("markers %v: %v", markers, err)
		}
	}
}

func TestInvalidCapabilities(t *testing.T) {
	for _, body := range []string{`{"version":2,"protocols":["awg"]}`, `{"version":1,"protocols":[]}`, `{"version":1,"protocols":[""]}`} {
		c := Client{http: &http.Client{Transport: reply(func(w http.ResponseWriter) { w.Write([]byte(body)) })}}
		if _, err := c.Capabilities(t.Context()); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestCapabilitiesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewClient(t.TempDir() + "/missing").Capabilities(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cancellation: %v", err)
	}
}

type exportGate struct {
	expected profiles.Profile
	data     []byte
	calls    atomic.Int32
}

func (g *exportGate) Protocols() []string { return []string{"awg"} }
func (g *exportGate) Ensure(context.Context, string, profiles.Profile) error {
	return errors.New("unexpected mutation")
}
func (g *exportGate) Observe(context.Context, string) (*profiles.Profile, error) { return nil, nil }
func (g *exportGate) Export(_ context.Context, p profiles.Profile) ([]byte, error) {
	g.calls.Add(1)
	if p != g.expected {
		return g.data, errors.New("mismatch")
	}
	return g.data, nil
}
func TestUnixExport(t *testing.T) {
	p := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	for _, allowed := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "s")
		l, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		g := &exportGate{expected: p, data: []byte("synthetic")}
		s := NewServer(g, func(*net.UnixConn) bool { return allowed })
		go s.Serve(l)
		defer s.Close()
		c := NewClient(path)
		ctx := t.Context()
		if !allowed {
			if data, e := c.Export(ctx, p); e == nil || data != nil || g.calls.Load() != 0 {
				t.Fatal("unapproved export")
			}
			continue
		}
		caps, e := c.Capabilities(ctx)
		if e != nil || !caps.Export {
			t.Fatal(caps, e)
		}
		if data, e := c.Export(ctx, p); e != nil || string(data) != "synthetic" {
			t.Fatal(e)
		}
		bad := p
		bad.Revoked = true
		bad.Version = 2
		if data, e := c.Export(ctx, bad); e == nil || data != nil || g.calls.Load() != 1 {
			t.Fatal("revoked export")
		}
		bad = p
		bad.OwnerID = "other"
		if data, e := c.Export(ctx, bad); e == nil || data != nil {
			t.Fatal("wrong owner")
		}
	}
}

func TestExportResponseLimits(t *testing.T) {
	for _, size := range []int{0, 12000, 12001, 16384} {
		c := Client{http: &http.Client{Transport: reply(func(w http.ResponseWriter) { json.NewEncoder(w).Encode(make([]byte, size)) })}}
		data, err := c.Export(t.Context(), profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1})
		if size == 12000 {
			if err != nil || len(data) != size {
				t.Fatal(size, err)
			}
		} else if err == nil || data != nil {
			t.Fatalf("accepted %d bytes", size)
		}
	}
}

func TestObserverCannotWriteOrExport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	g := &exportGate{data: []byte("synthetic")}
	srv := NewObserverServer(g, func(*net.UnixConn) bool { return true })
	defer srv.Close()
	go srv.Serve(l)
	c := NewClient(path)
	defer c.http.CloseIdleConnections()
	if caps, err := c.Capabilities(t.Context()); err != nil || caps.Export {
		t.Fatalf("observer capabilities %+v %v", caps, err)
	}
	if _, err := c.Observe(t.Context(), "p"); err != nil {
		t.Fatal(err)
	}
	p := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	if err := c.call(t.Context(), "profile-count", struct{}{}, http.StatusForbidden, nil); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"ensure", "export", "profile-count", "unknown", "%65nsure", "observe/../ensure"} {
		var body any = p
		if method != "export" {
			body = mutation{"op", p}
		}
		if err := c.call(t.Context(), method, body, http.StatusForbidden, nil); err != nil {
			t.Fatal(err)
		}
	}
	if g.calls.Load() != 0 {
		t.Fatal("export invoked")
	}
}

func TestInvalidProfileCount(t *testing.T) {
	for _, body := range []string{"null", "-1", "1.5", "{}", "0 1"} {
		c := Client{http: &http.Client{Transport: reply(func(w http.ResponseWriter) { w.Write([]byte(body)) })}}
		if _, err := c.ProfileCount(t.Context()); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}
