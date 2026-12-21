package runtimeport

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type cascadeGateStub struct {
	applied []cascade.Config
	obs     *cascade.Observation
	fail    error
}

func (g *cascadeGateStub) Protocols() []string { return []string{"awg"} }
func (g *cascadeGateStub) Ensure(context.Context, string, profiles.Profile) error {
	return errors.New("unexpected")
}
func (g *cascadeGateStub) Observe(context.Context, string) (*profiles.Profile, error) {
	return nil, nil
}
func (g *cascadeGateStub) ApplyCascade(_ context.Context, op string, cfg cascade.Config) error {
	if g.fail != nil {
		return g.fail
	}
	g.applied = append(g.applied, cfg)
	g.obs = &cascade.Observation{CascadeID: cfg.CascadeID, Version: cfg.Version, PolicyVersion: cfg.PolicyVersion, ActiveExit: cfg.Exits[0].ID, Status: "active", OperationID: op, ObservedAt: time.Unix(1_700_000_000, 0)}
	return nil
}
func (g *cascadeGateStub) ObserveCascade(context.Context, string) (*cascade.Observation, error) {
	return g.obs, nil
}

func TestCascadeRuntimePort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	gate := &cascadeGateStub{}
	srv := NewServer(gate, func(*net.UnixConn) bool { return true })
	go srv.Serve(l)
	defer srv.Close()
	c := NewClient(path)
	defer c.http.CloseIdleConnections()
	caps, err := c.Capabilities(t.Context())
	if err != nil || !caps.Cascade || caps.Export {
		t.Fatalf("caps=%+v err=%v", caps, err)
	}
	cfg := cascade.Config{OperationID: "op-1", CascadeID: "c1", Version: 1, PolicyVersion: 1, Protocol: "awg",
		Exits: []cascade.Exit{{ID: "exit-1", Priority: 1, Enabled: true}}, Health: cascade.DefaultHealthConfig()}
	if err := c.ApplyCascade(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	if len(gate.applied) != 1 {
		t.Fatalf("applied=%d", len(gate.applied))
	}
	obs, err := c.ObserveCascade(t.Context(), "c1")
	if err != nil || obs == nil || obs.ActiveExit != "exit-1" || obs.Status != "active" {
		t.Fatalf("observe: %+v %v", obs, err)
	}
	gate.fail = cascade.ErrOperationConflict
	if err := c.ApplyCascade(t.Context(), cfg); !errors.Is(err, cascade.ErrOperationConflict) {
		t.Fatalf("conflict mapping: %v", err)
	}
	// Observer server must not expose cascade mutation.
	path2 := filepath.Join(t.TempDir(), "obs")
	l2, err := net.Listen("unix", path2)
	if err != nil {
		t.Fatal(err)
	}
	obsSrv := NewObserverServer(&cascadeGateStub{}, func(*net.UnixConn) bool { return true })
	go obsSrv.Serve(l2)
	defer obsSrv.Close()
	oc := NewClient(path2)
	defer oc.http.CloseIdleConnections()
	if caps, err := oc.Capabilities(t.Context()); err != nil || caps.Cascade {
		t.Fatalf("observer caps=%+v err=%v", caps, err)
	}
}
