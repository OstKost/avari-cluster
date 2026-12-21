package cascade

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"time"
)

func baseConfig(op string, version uint64) Config {
	return Config{
		OperationID: op, CascadeID: "awg-cascade", Version: version, PolicyVersion: 1, Protocol: "awg",
		Exits:  []Exit{{ID: "exit-1", Priority: 1, Enabled: true}, {ID: "exit-2", Priority: 2, Enabled: true}},
		Health: HealthConfig{Interval: time.Second, Timeout: time.Second, UnhealthyThreshold: 1, HealthyThreshold: 1, Cooldown: 30 * time.Second},
	}
}

type fakeGate struct {
	applies    int
	active     string
	status     string
	version    uint64
	policy     uint64
	observeErr error
}

func (g *fakeGate) ApplyCascade(_ context.Context, _ string, cfg Config) error {
	g.applies++
	g.version = cfg.Version
	g.policy = cfg.PolicyVersion
	if g.active == "" {
		g.active = cfg.Exits[0].ID
		g.status = "active"
	}
	return nil
}
func (g *fakeGate) ObserveCascade(_ context.Context, id string) (*Observation, error) {
	if g.observeErr != nil {
		return nil, g.observeErr
	}
	v, p := g.version, g.policy
	if v == 0 {
		v, p = 1, 1
	}
	return &Observation{CascadeID: id, Version: v, PolicyVersion: p, ActiveExit: g.active, Status: g.status, ObservedAt: time.Now()}, nil
}

func TestApplyIdempotentConflictAndRecovery(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)
	gate := &fakeGate{}
	engine := &Engine{Store: NewMemoryStore(), Gate: gate, Now: func() time.Time { return now }}
	cfg := baseConfig("op-1", 1)
	obs, err := engine.ApplyCascade(ctx, cfg)
	if err != nil || obs.ActiveExit != "exit-1" || gate.applies != 1 {
		t.Fatalf("apply: %+v %v applies=%d", obs, err, gate.applies)
	}
	// Same operation and content is idempotent and does not call Gate again.
	if _, err := engine.ApplyCascade(ctx, cfg); err != nil || gate.applies != 1 {
		t.Fatalf("idempotent apply: %v applies=%d", err, gate.applies)
	}
	// Same operation ID with different content conflicts.
	changed := cfg
	changed.PolicyVersion = 2
	if _, err := engine.ApplyCascade(ctx, changed); !errors.Is(err, ErrOperationConflict) {
		t.Fatalf("operation reuse: %v", err)
	}
	// Same version with different content conflicts; stale version rejected.
	other := baseConfig("op-2", 1)
	other.PolicyVersion = 2
	if _, err := engine.ApplyCascade(ctx, other); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("version conflict: %v", err)
	}
	// Lost reply/crash before observation: pending intent, recover without second mutation.
	gate2 := &fakeGate{observeErr: errors.New("lost")}
	engine2 := &Engine{Store: NewMemoryStore(), Gate: gate2, Now: func() time.Time { return now }}
	if _, err := engine2.ApplyCascade(ctx, cfg); !errors.Is(err, ErrUnconfirmed) || gate2.applies != 1 {
		t.Fatalf("unconfirmed apply: %v applies=%d", err, gate2.applies)
	}
	intent, err := engine2.Store.GetIntent(ctx, "op-1")
	if err != nil || intent.Status != "Pending" {
		t.Fatalf("intent=%+v err=%v", intent, err)
	}
	gate2.observeErr = nil
	obs, err = engine2.Recover(ctx, "op-1")
	if err != nil || obs.ActiveExit != "exit-1" || gate2.applies != 1 {
		t.Fatalf("recover: %+v %v applies=%d", obs, err, gate2.applies)
	}
	// Stale version after applied state.
	engine3 := &Engine{Store: engine2.Store, Gate: gate2, Now: func() time.Time { return now }}
	v2 := baseConfig("op-3", 2)
	if _, err := engine3.ApplyCascade(ctx, v2); err != nil {
		t.Fatal(err)
	}
	if _, err := engine3.ApplyCascade(ctx, baseConfig("op-4", 1)); !errors.Is(err, ErrStaleVersion) {
		t.Fatalf("stale version: %v", err)
	}
}

func TestSQLiteStoreRecovery(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cascade.db")
	store, err := OpenSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	gate := &fakeGate{observeErr: errors.New("lost")}
	engine := &Engine{Store: store, Gate: gate}
	cfg := baseConfig("op-1", 1)
	if _, err := engine.ApplyCascade(ctx, cfg); !errors.Is(err, ErrUnconfirmed) {
		t.Fatalf("expected unconfirmed: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store2, err := OpenSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	gate.observeErr = nil
	engine2 := &Engine{Store: store2, Gate: gate}
	obs, err := engine2.Recover(ctx, "op-1")
	if err != nil || obs.Status != "active" || gate.applies != 1 {
		t.Fatalf("recovery after restart: %+v %v applies=%d", obs, err, gate.applies)
	}
}

func TestStickyFailoverFailClosedAndManualSwitch(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)
	cfg := baseConfig("op-1", 1)
	cfg.Health.Cooldown = 30 * time.Second
	prev := State{}
	// Both exits healthy; priority 1 selected.
	st, err := Evaluate(cfg, prev, []HealthResult{{ExitID: "exit-1", Healthy: true, At: now}, {ExitID: "exit-2", Healthy: true, At: now}}, now)
	if err != nil || st.ActiveExit != "exit-1" || st.Status != "active" {
		t.Fatalf("initial: %+v %v", st, err)
	}
	// Active exit fails -> failover to exit-2.
	now = now.Add(time.Second)
	st, err = Evaluate(cfg, st, []HealthResult{{ExitID: "exit-1", Healthy: false, Error: "egress failed", At: now}, {ExitID: "exit-2", Healthy: true, At: now}}, now)
	if err != nil || st.ActiveExit != "exit-2" || st.LastSwitchReason != "failover" {
		t.Fatalf("failover: %+v %v", st, err)
	}
	// Priority exit recovers; sticky policy must NOT fail back.
	now = now.Add(time.Second)
	st, err = Evaluate(cfg, st, []HealthResult{{ExitID: "exit-1", Healthy: true, At: now}, {ExitID: "exit-2", Healthy: true, At: now}}, now)
	if err != nil || st.ActiveExit != "exit-2" {
		t.Fatalf("failback occurred: %+v %v", st, err)
	}
	// All exits fail -> unavailable fail closed.
	now = now.Add(time.Second)
	st, err = Evaluate(cfg, st, []HealthResult{{ExitID: "exit-1", Healthy: false, At: now}, {ExitID: "exit-2", Healthy: false, At: now}}, now)
	if err != nil || st.Status != "unavailable" || st.ActiveExit != "" || st.LastSwitchReason != "fail_closed_no_healthy_exit" {
		t.Fatalf("fail closed: %+v %v", st, err)
	}
	// Manual switch requires healthy enabled exit; force is explicit and audited.
	cfg2 := cfg
	cfg2.Version = 2
	cfg2.OperationID = "op-manual"
	cfg2.ManualExit = "exit-2"
	if _, err := Evaluate(cfg2, st, nil, now); !errors.Is(err, ErrUnhealthyExit) {
		t.Fatalf("manual unhealthy accepted: %v", err)
	}
	cfg2.Force = true
	engine := &Engine{Store: NewMemoryStore(), Now: func() time.Time { return now }}
	engine.Store.SaveState(ctx, st)
	var audits []AuditEvent
	engine.Audit = func(e AuditEvent) { audits = append(audits, e) }
	next, err := engine.ApplyHealth(ctx, cfg2, nil, now)
	if err != nil || next.ActiveExit != "exit-2" || next.LastSwitchReason != "manual_force" {
		t.Fatalf("force manual: %+v %v", next, err)
	}
	found := false
	for _, a := range audits {
		if a.Action == "manual_switch" && a.Outcome == "Forced" {
			found = true
		}
	}
	if !found {
		t.Fatalf("force manual not audited: %+v", audits)
	}
}

func TestSplitRoutingTCPUDNDNSAndFailClosed(t *testing.T) {
	policy := Policy{Version: 3, Rules: []Rule{
		{Kind: "domain-suffix", Value: "example.com", Action: Direct},
		{Kind: "ip-cidr", Value: "192.0.2.0/24", Action: Direct},
		{Kind: "port", Value: "53", Action: Cascade},
	}}
	if err := policy.Validate(); err != nil {
		t.Fatal(err)
	}
	ipDirect := netip.MustParseAddr("192.0.2.5")
	ipOther := netip.MustParseAddr("203.0.113.5")
	cases := []struct {
		name string
		flow Flow
		want Action
	}{
		{"domain direct", Flow{Domain: "api.example.com", Transport: "tcp", Port: 443}, Direct},
		{"domain suffix exact", Flow{Domain: "example.com", Transport: "tcp", Port: 443}, Direct},
		{"other domain cascade", Flow{Domain: "other.test", Transport: "tcp", Port: 443}, Cascade},
		{"ip direct", Flow{IP: ipDirect, Transport: "tcp", Port: 443}, Direct},
		{"udp direct ip", Flow{IP: ipDirect, Transport: "udp", Port: 443}, Direct},
		{"dns direct by ip rule", Flow{IP: ipDirect, Port: 53, Transport: "udp", DNS: true}, Direct},
		{"dns cascade default", Flow{IP: ipOther, Port: 53, Transport: "udp", DNS: true}, Cascade},
		{"tcp default cascade", Flow{IP: ipOther, Transport: "tcp", Port: 443}, Cascade},
	}
	for _, tc := range cases {
		if got := Route(true, &policy, 3, tc.flow); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.name, got, tc.want)
		}
	}
	// Unknown profile, missing/mismatched policy version, invalid policy fail closed.
	if got := Route(false, &policy, 3, Flow{Domain: "api.example.com"}); got != Cascade {
		t.Fatalf("unknown profile bypassed fail closed: %s", got)
	}
	if got := Route(true, &policy, 2, Flow{Domain: "api.example.com"}); got != Cascade {
		t.Fatalf("policy version mismatch bypassed fail closed: %s", got)
	}
	if got := Route(true, nil, 3, Flow{Domain: "api.example.com"}); got != Cascade {
		t.Fatalf("nil policy bypassed fail closed: %s", got)
	}
	bad := Policy{Version: 1, Rules: []Rule{{Kind: "process-name", Value: "curl", Action: Direct}}}
	if bad.Validate() == nil {
		t.Fatal("unsupported rule kind accepted")
	}
	if got := Route(true, &bad, 1, Flow{Domain: "api.example.com"}); got != Cascade {
		t.Fatalf("invalid policy not fail closed: %s", got)
	}
	if err := (Policy{Version: 1, Rules: []Rule{{Kind: "ip-cidr", Value: "not-a-cidr", Action: Direct}}}).Validate(); err == nil {
		t.Fatal("invalid cidr accepted")
	}
}

func TestLocalFailoverWorksWithCollectorDown(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	// A Collector endpoint is intentionally unreachable: failover is local.
	srv := httptest.NewServer(nil)
	url := srv.URL
	srv.Close()
	_ = url
	cfg := baseConfig("op-1", 1)
	st, err := Evaluate(cfg, State{}, []HealthResult{{ExitID: "exit-1", Healthy: true, At: now}, {ExitID: "exit-2", Healthy: true, At: now}}, now)
	if err != nil || st.ActiveExit != "exit-1" {
		t.Fatal(st, err)
	}
	now = now.Add(time.Second)
	st, err = Evaluate(cfg, st, []HealthResult{{ExitID: "exit-1", Healthy: false, At: now}, {ExitID: "exit-2", Healthy: true, At: now}}, now)
	if err != nil || st.ActiveExit != "exit-2" {
		t.Fatalf("local failover failed without Collector: %+v %v", st, err)
	}
	// Direct remains allowed while cascade class would be unavailable.
	policy := Policy{Version: 1, Rules: []Rule{{Kind: "domain-suffix", Value: "direct.test", Action: Direct}}}
	if got := Route(true, &policy, 1, Flow{Domain: "direct.test"}); got != Direct {
		t.Fatalf("direct blocked during cascade fail closed: %s", got)
	}
}
