package cascaderuntime

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
)

type fakeDriver struct {
	mu        sync.Mutex
	active    string
	failClose int
	applies   int
	closed    bool
	failApply bool
}

func (d *fakeDriver) Apply(_ context.Context, active string, exit ExitConfig, _ cascade.Policy) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if exit.ID != active {
		return errors.New("exit mismatch")
	}
	if d.failApply {
		return errors.New("apply failed")
	}
	d.active = active
	d.applies++
	return nil
}

func (d *fakeDriver) FailClosed(context.Context, cascade.Policy) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active = ""
	d.failClose++
	return nil
}

func (d *fakeDriver) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	return nil
}

func (d *fakeDriver) state() (string, int, int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.active, d.applies, d.failClose
}

func testFileConfig() FileConfig {
	return FileConfig{
		CascadeID: "c1", Protocol: "awg",
		Policy: cascade.Policy{Version: 1, Rules: []cascade.Rule{
			{Kind: "ip-cidr", Value: "10.90.0.20/32", Action: cascade.Direct},
			{Kind: "port", Value: "53", Action: cascade.Cascade},
		}},
		Exits: []ExitConfig{
			{ID: "exit-1", Interface: "ce1", ProbeURL: "http://10.90.0.10/"},
			{ID: "exit-2", Interface: "ce2", ProbeURL: "http://10.90.0.10/"},
		},
	}
}

func testCascadeConfig(op string, version uint64) cascade.Config {
	return cascade.Config{
		OperationID: op, CascadeID: "c1", Version: version, PolicyVersion: 1, Protocol: "awg",
		Exits:  []cascade.Exit{{ID: "exit-1", Priority: 1, Enabled: true}, {ID: "exit-2", Priority: 2, Enabled: true}},
		Health: cascade.HealthConfig{Interval: 20 * time.Millisecond, Timeout: 20 * time.Millisecond, UnhealthyThreshold: 1, HealthyThreshold: 1, Cooldown: 10 * time.Millisecond},
	}
}

func openTestGate(t *testing.T, driver *fakeDriver, probe ProbeFunc) (*Gate, *time.Time) {
	t.Helper()
	now := time.Unix(1_700_000_000, 0)
	g, err := Open(filepath.Join(t.TempDir(), "cascade.db"), testFileConfig(), WithDriver(driver), WithProbe(probe), WithNow(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return g, &now
}

func TestRecoverSurvivesPolicyVersionUpgrade(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cascade.db")
	now := time.Unix(1_700_000_000, 0)
	probe := func(context.Context, ExitConfig, time.Duration) error { return nil }
	oldCfg := testFileConfig()
	d1 := &fakeDriver{}
	g1, err := Open(path, oldCfg, WithDriver(d1), WithProbe(probe), WithNow(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	if err := g1.ApplyCascade(ctx, "op-1", testCascadeConfig("op-1", 1)); err != nil {
		t.Fatal(err)
	}
	if err := g1.Close(); err != nil {
		t.Fatal(err)
	}
	newCfg := testFileConfig()
	newCfg.Policy = cascade.Policy{Version: 2, Rules: []cascade.Rule{{Kind: "ip-cidr", Value: "10.91.0.0/16", Action: cascade.Direct}}}
	d2 := &fakeDriver{}
	g2, err := Open(path, newCfg, WithDriver(d2), WithProbe(probe), WithNow(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	defer g2.Close()
	if err := g2.Recover(ctx); err != nil {
		t.Fatalf("policy upgrade must not kill runtime: %v", err)
	}
	obs, err := g2.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.Status != "unavailable" || obs.ActiveExit != "" {
		t.Fatalf("expected fail-closed observation: %+v %v", obs, err)
	}
	upgraded := testCascadeConfig("op-2", 2)
	upgraded.PolicyVersion = 2
	if err := g2.ApplyCascade(ctx, "op-2", upgraded); err != nil {
		t.Fatalf("apply upgraded policy: %v", err)
	}
	obs, err = g2.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.Status != "active" || obs.PolicyVersion != 2 {
		t.Fatalf("observe upgraded: %+v %v", obs, err)
	}
}

func TestApplyObserveIdempotencyAndVersioning(t *testing.T) {
	ctx := context.Background()
	driver := &fakeDriver{}
	healthy := map[string]bool{"exit-1": true, "exit-2": true}
	g, _ := openTestGate(t, driver, func(_ context.Context, exit ExitConfig, _ time.Duration) error {
		if !healthy[exit.ID] {
			return errors.New("unhealthy")
		}
		return nil
	})
	cfg := testCascadeConfig("op-1", 1)
	if err := g.ApplyCascade(ctx, "op-1", cfg); err != nil {
		t.Fatal(err)
	}
	obs, err := g.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.ActiveExit != "exit-1" || obs.Status != "active" || obs.Version != 1 {
		t.Fatalf("observe: %+v %v", obs, err)
	}
	active, applies, _ := driver.state()
	if active != "exit-1" || applies != 1 {
		t.Fatalf("driver: %q %d", active, applies)
	}
	if err := g.ApplyCascade(ctx, "op-1", cfg); err != nil || driver.stateApplies() != 1 {
		t.Fatalf("idempotent retry: %v", err)
	}
	changed := cfg
	changed.PolicyVersion = 1
	changed.Exits = []cascade.Exit{{ID: "exit-2", Priority: 1, Enabled: true}}
	if err := g.ApplyCascade(ctx, "op-1", changed); !errors.Is(err, cascade.ErrOperationConflict) {
		t.Fatalf("operation reuse: %v", err)
	}
	v2 := testCascadeConfig("op-2", 2)
	if err := g.ApplyCascade(ctx, "op-2", v2); err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyCascade(ctx, "op-3", testCascadeConfig("op-3", 1)); !errors.Is(err, cascade.ErrStaleVersion) {
		t.Fatalf("stale version: %v", err)
	}
	conflict := testCascadeConfig("op-4", 2)
	conflict.Exits[1].Enabled = false
	if err := g.ApplyCascade(ctx, "op-4", conflict); !errors.Is(err, cascade.ErrVersionConflict) {
		t.Fatalf("version conflict: %v", err)
	}
}

func (d *fakeDriver) stateApplies() int {
	_, n, _ := d.state()
	return n
}

func TestStickyFailoverFailClosedAndNoFailback(t *testing.T) {
	ctx := context.Background()
	driver := &fakeDriver{}
	healthy := map[string]bool{"exit-1": true, "exit-2": true}
	g, now := openTestGate(t, driver, func(_ context.Context, exit ExitConfig, _ time.Duration) error {
		if !healthy[exit.ID] {
			return errors.New("egress down")
		}
		return nil
	})
	if err := g.ApplyCascade(ctx, "op-1", testCascadeConfig("op-1", 1)); err != nil {
		t.Fatal(err)
	}
	if active, _, _ := driver.state(); active != "exit-1" {
		t.Fatalf("initial active=%q", active)
	}
	// Exit 1 fails: failover to exit 2.
	healthy["exit-1"] = false
	if err := g.tick(ctx); err != nil {
		t.Fatal(err)
	}
	obs, _ := g.ObserveCascade(ctx, "c1")
	if obs.ActiveExit != "exit-2" || obs.LastSwitchReason != "failover" {
		t.Fatalf("failover: %+v", obs)
	}
	if active, _, _ := driver.state(); active != "exit-2" {
		t.Fatalf("driver failover=%q", active)
	}
	// Exit 1 recovers: sticky policy must not fail back.
	healthy["exit-1"] = true
	if err := g.tick(ctx); err != nil {
		t.Fatal(err)
	}
	obs, _ = g.ObserveCascade(ctx, "c1")
	if obs.ActiveExit != "exit-2" {
		t.Fatalf("unexpected failback: %+v", obs)
	}
	// Both fail: fail closed and direct stays independent.
	healthy["exit-2"] = false
	if err := g.tick(ctx); err != nil {
		t.Fatal(err)
	}
	obs, _ = g.ObserveCascade(ctx, "c1")
	if obs.Status != "unavailable" || obs.ActiveExit != "" || obs.LastSwitchReason != "fail_closed_no_healthy_exit" {
		t.Fatalf("fail closed: %+v", obs)
	}
	if active, _, fails := driver.state(); active != "" || fails < 2 {
		t.Fatalf("driver fail closed active=%q fails=%d", active, fails)
	}
	// After cooldown and recovery, priority selection restores exit-1.
	*now = now.Add(20 * time.Millisecond)
	healthy["exit-1"] = true
	healthy["exit-2"] = true
	if err := g.tick(ctx); err != nil {
		t.Fatal(err)
	}
	obs, _ = g.ObserveCascade(ctx, "c1")
	if obs.ActiveExit != "exit-1" || obs.Status != "active" {
		t.Fatalf("recovery: %+v", obs)
	}
}

func TestManualSwitchAndRestartRecovery(t *testing.T) {
	ctx := context.Background()
	driver := &fakeDriver{}
	g, _ := openTestGate(t, driver, func(context.Context, ExitConfig, time.Duration) error { return nil })
	cfg := testCascadeConfig("op-1", 1)
	if err := g.ApplyCascade(ctx, "op-1", cfg); err != nil {
		t.Fatal(err)
	}
	manual := testCascadeConfig("op-2", 2)
	manual.ManualExit = "exit-2"
	if err := g.ApplyCascade(ctx, "op-2", manual); err != nil {
		t.Fatal(err)
	}
	obs, _ := g.ObserveCascade(ctx, "c1")
	if obs.ActiveExit != "exit-2" || obs.LastSwitchReason != "manual" {
		t.Fatalf("manual: %+v", obs)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	// Restart with the same DB and a fresh driver: recovered active exit is applied.
	path := filepath.Join(t.TempDir(), "recover.db")
	first, err := Open(path, testFileConfig(), WithDriver(&fakeDriver{}), WithProbe(func(context.Context, ExitConfig, time.Duration) error { return nil }))
	if err != nil {
		t.Fatal(err)
	}
	if err := first.ApplyCascade(ctx, "op-1", cfg); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	secondDriver := &fakeDriver{}
	second, err := Open(path, testFileConfig(), WithDriver(secondDriver), WithProbe(func(context.Context, ExitConfig, time.Duration) error { return nil }))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := second.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if active, _, _ := secondDriver.state(); active != "exit-1" {
		t.Fatalf("recovered active=%q", active)
	}
	obs, err = second.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.ActiveExit != "exit-1" {
		t.Fatalf("recovered observation: %+v %v", obs, err)
	}
}

func TestManualSwitchRestartIsIdempotentAndSticky(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "manual-restart.db")
	healthy := map[string]bool{"exit-1": true, "exit-2": true}
	probe := func(_ context.Context, exit ExitConfig, _ time.Duration) error {
		if !healthy[exit.ID] {
			return errors.New("unhealthy")
		}
		return nil
	}
	open := func(driver *fakeDriver) *Gate {
		g, err := Open(path, testFileConfig(), WithDriver(driver), WithProbe(probe), WithNow(func() time.Time { return time.Unix(1_700_000_000, 0) }))
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	v1 := testCascadeConfig("op-1", 1)
	manual := testCascadeConfig("op-2", 2)
	manual.ManualExit = "exit-2"
	first := open(&fakeDriver{})
	if err := first.ApplyCascade(ctx, "op-1", v1); err != nil {
		t.Fatal(err)
	}
	if err := first.ApplyCascade(ctx, "op-2", manual); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	// First restart after the manual switch must recover the same active exit.
	d2 := &fakeDriver{}
	second := open(d2)
	if err := second.Recover(ctx); err != nil {
		t.Fatalf("first restart after manual switch: %v", err)
	}
	obs, err := second.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.ActiveExit != "exit-2" || obs.Version != 2 || obs.Status != "active" {
		t.Fatalf("first restart observation: %+v %v", obs, err)
	}
	if active, _, _ := d2.state(); active != "exit-2" {
		t.Fatalf("first restart datapath: %q", active)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	// A second restart must not hit cascade version conflict.
	d3 := &fakeDriver{}
	third := open(d3)
	if err := third.Recover(ctx); err != nil {
		t.Fatalf("second restart after manual switch: %v", err)
	}
	obs, err = third.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.ActiveExit != "exit-2" || obs.Version != 2 {
		t.Fatalf("second restart observation: %+v %v", obs, err)
	}
	// Sticky semantics: recovery must not fail back to priority exit-1.
	if active, _, _ := d3.state(); active != "exit-2" {
		t.Fatalf("second restart failed back: %q", active)
	}
	// Automatic failover after manual switch, then restart keeps the failed-over exit.
	healthy["exit-2"] = false
	if err := third.tick(ctx); err != nil {
		t.Fatal(err)
	}
	obs, err = third.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.ActiveExit != "exit-1" || obs.LastSwitchReason != "failover" {
		t.Fatalf("failover after manual switch: %+v %v", obs, err)
	}
	if err := third.Close(); err != nil {
		t.Fatal(err)
	}
	d4 := &fakeDriver{}
	fourth := open(d4)
	if err := fourth.Recover(ctx); err != nil {
		t.Fatalf("restart after failover: %v", err)
	}
	defer fourth.Close()
	obs, err = fourth.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.ActiveExit != "exit-1" || obs.Version != 2 || obs.Status != "active" {
		t.Fatalf("restart after failover observation: %+v %v", obs, err)
	}
	if active, _, _ := d4.state(); active != "exit-1" {
		t.Fatalf("restart after failover datapath: %q", active)
	}
}

func TestLegacyManualDigestDatabaseRecovers(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	probe := func(context.Context, ExitConfig, time.Duration) error { return nil }
	first, err := Open(path, testFileConfig(), WithDriver(&fakeDriver{}), WithProbe(probe))
	if err != nil {
		t.Fatal(err)
	}
	manual := testCascadeConfig("op-legacy", 2)
	manual.ManualExit = "exit-2"
	legacyDigest := manual.LegacyDigests()[0]
	intent := cascade.Intent{OperationID: manual.OperationID, Digest: legacyDigest, Status: "Applied", Config: manual}
	if err := first.store.SaveIntent(ctx, intent); err != nil {
		t.Fatal(err)
	}
	legacyState := cascade.State{CascadeID: "c1", Version: 2, PolicyVersion: 1, Protocol: "awg", ConfigDigest: legacyDigest, ActiveExit: "exit-2", Status: "active", OperationID: manual.OperationID}
	if err := first.store.SaveState(ctx, legacyState); err != nil {
		t.Fatal(err)
	}
	_ = first.Close()
	second, err := Open(path, testFileConfig(), WithDriver(&fakeDriver{}), WithProbe(probe))
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Recover(ctx); err != nil {
		t.Fatalf("legacy restart: %v", err)
	}
	if err := second.Recover(ctx); err != nil {
		t.Fatalf("legacy second recover: %v", err)
	}
	obs, err := second.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.ActiveExit != "exit-2" || obs.Version != 2 {
		t.Fatalf("legacy observation: %+v %v", obs, err)
	}
	_ = second.Close()
}

func TestPendingIntentReconciledAfterRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pending.db")
	probe := func(context.Context, ExitConfig, time.Duration) error { return nil }
	first, err := Open(path, testFileConfig(), WithDriver(&fakeDriver{}), WithProbe(probe))
	if err != nil {
		t.Fatal(err)
	}
	cfg := testCascadeConfig("op-pending", 1)
	intent := cascade.Intent{OperationID: cfg.OperationID, Digest: cfg.Digest(), Status: "Pending", Config: cfg}
	if err := first.store.SaveIntent(ctx, intent); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	driver := &fakeDriver{}
	second, err := Open(path, testFileConfig(), WithDriver(driver), WithProbe(probe))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := second.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	obs, err := second.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.Version != 1 || obs.Status != "active" || obs.OperationID != "op-pending" {
		t.Fatalf("pending recovery observation: %+v %v", obs, err)
	}
	if active, _, _ := driver.state(); active != "exit-1" {
		t.Fatalf("pending recovery datapath=%q", active)
	}
	stored, err := second.store.GetIntent(ctx, "op-pending")
	if err != nil || stored.Status != "Applied" || stored.State == nil {
		t.Fatalf("pending intent not confirmed: %+v %v", stored, err)
	}
}

func TestCrashAfterStateSavedDoesNotRollBackOrMisreport(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "statecrash.db")
	probe := func(context.Context, ExitConfig, time.Duration) error { return nil }
	first, err := Open(path, testFileConfig(), WithDriver(&fakeDriver{}), WithProbe(probe))
	if err != nil {
		t.Fatal(err)
	}
	v1 := testCascadeConfig("op-1", 1)
	if err := first.ApplyCascade(ctx, "op-1", v1); err != nil {
		t.Fatal(err)
	}
	v2 := testCascadeConfig("op-2", 2)
	v2.ManualExit = "exit-2"
	if err := first.store.SaveIntent(ctx, cascade.Intent{OperationID: v2.OperationID, Digest: v2.Digest(), Status: "Pending", Config: v2}); err != nil {
		t.Fatal(err)
	}
	// Crash after the datapath was applied and state saved, before the
	// intent was marked Applied.
	if err := first.applyConfigLocked(ctx, v2); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	driver := &fakeDriver{}
	second, err := Open(path, testFileConfig(), WithDriver(driver), WithProbe(probe))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := second.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	obs, err := second.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.Version != 2 || obs.Status != "active" || obs.ActiveExit != "exit-2" {
		t.Fatalf("recovered state: %+v %v", obs, err)
	}
	if active, _, _ := driver.state(); active != "exit-2" {
		t.Fatalf("recovered datapath=%q", active)
	}
}

func TestPeriodicRecoverDoesNotFlapConfirmedDatapath(t *testing.T) {
	ctx := context.Background()
	driver := &fakeDriver{}
	g, _ := openTestGate(t, driver, func(context.Context, ExitConfig, time.Duration) error { return nil })
	if err := g.ApplyCascade(ctx, "op-1", testCascadeConfig("op-1", 1)); err != nil {
		t.Fatal(err)
	}
	_, applies, fails := driver.state()
	for range 3 {
		if err := g.Recover(ctx); err != nil {
			t.Fatal(err)
		}
	}
	active, afterApplies, afterFails := driver.state()
	if active != "exit-1" || afterApplies != applies || afterFails != fails {
		t.Fatalf("recover flapped datapath: active=%q applies=%d/%d fails=%d/%d", active, afterApplies, applies, afterFails, fails)
	}
}

func TestPendingReplayCannotDowngradeNewerVersion(t *testing.T) {
	ctx := context.Background()
	driver := &fakeDriver{}
	g, _ := openTestGate(t, driver, func(context.Context, ExitConfig, time.Duration) error { return nil })
	v1 := testCascadeConfig("op-1", 1)
	if err := g.ApplyCascade(ctx, "op-1", v1); err != nil {
		t.Fatal(err)
	}
	pending := testCascadeConfig("op-2", 2)
	pending.ManualExit = "exit-2"
	if err := g.store.SaveIntent(ctx, cascade.Intent{OperationID: pending.OperationID, Digest: pending.Digest(), Status: "Pending", Config: pending}); err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyCascade(ctx, "op-3", testCascadeConfig("op-3", 3)); err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyCascade(ctx, "op-2", pending); !errors.Is(err, cascade.ErrStaleVersion) {
		t.Fatalf("stale pending replay accepted: %v", err)
	}
	obs, err := g.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.Version != 3 {
		t.Fatalf("stale replay changed state: %+v %v", obs, err)
	}
}

func TestUnconfirmedSaveFailsClosed(t *testing.T) {
	ctx := context.Background()
	driver := &fakeDriver{}
	g, _ := openTestGate(t, driver, func(context.Context, ExitConfig, time.Duration) error { return nil })
	cfg := testCascadeConfig("op-1", 1)
	if err := g.ApplyCascade(ctx, "op-1", cfg); err != nil {
		t.Fatal(err)
	}
	if err := g.store.Close(); err != nil {
		t.Fatal(err)
	}
	next := cascade.State{CascadeID: "c1", Version: 2, PolicyVersion: 1, Protocol: "awg", Status: "active", ActiveExit: "exit-2"}
	if err := g.applyStateLocked(ctx, cfg, next); err == nil {
		t.Fatal("save failure reported success")
	}
	if active, _, fails := driver.state(); active != "" || fails < 2 {
		t.Fatalf("datapath not failed closed: active=%q fails=%d", active, fails)
	}
	if !g.needsReapply {
		t.Fatal("failed confirmation not marked for reapply")
	}
}

func TestApplyFailureFailsClosedAndObservationDoesNotReportActive(t *testing.T) {
	ctx := context.Background()
	driver := &fakeDriver{}
	g, _ := openTestGate(t, driver, func(context.Context, ExitConfig, time.Duration) error { return nil })
	v1 := testCascadeConfig("op-1", 1)
	if err := g.ApplyCascade(ctx, "op-1", v1); err != nil {
		t.Fatal(err)
	}
	driver.mu.Lock()
	driver.failApply = true
	driver.mu.Unlock()
	if err := g.ApplyCascade(ctx, "op-2", testCascadeConfig("op-2", 2)); err == nil {
		t.Fatal("failed apply reported success")
	}
	if active, _, _ := driver.state(); active != "" {
		t.Fatalf("failed apply left datapath active=%q", active)
	}
	obs, err := g.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.Status != "unavailable" || obs.ActiveExit != "" || obs.Version != 1 {
		t.Fatalf("failed apply observation: %+v %v", obs, err)
	}
	driver.mu.Lock()
	driver.failApply = false
	driver.mu.Unlock()
	if err := g.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	obs, err = g.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.Status != "active" || obs.Version != 2 || obs.OperationID != "op-2" {
		t.Fatalf("pending recovery after apply failure: %+v %v", obs, err)
	}
}

type verifyingDriver struct {
	*fakeDriver
	failVerify bool
}

func (d *verifyingDriver) Verify(context.Context, string, ExitConfig, cascade.Policy) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failVerify {
		return errors.New("kernel datapath drifted")
	}
	return nil
}

func TestDatapathDriftFailsClosedAndRecovers(t *testing.T) {
	ctx := context.Background()
	driver := &verifyingDriver{fakeDriver: &fakeDriver{}}
	g, _ := openTestGate(t, driver.fakeDriver, func(context.Context, ExitConfig, time.Duration) error { return nil })
	// Replace the injected driver with the verifying wrapper.
	g.driver = driver
	if err := g.ApplyCascade(ctx, "op-1", testCascadeConfig("op-1", 1)); err != nil {
		t.Fatal(err)
	}
	driver.mu.Lock()
	driver.failVerify = true
	driver.mu.Unlock()
	obs, err := g.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.Status != "unavailable" || obs.ActiveExit != "" {
		t.Fatalf("drift observation: %+v %v", obs, err)
	}
	if active, _, _ := driver.state(); active != "" {
		t.Fatalf("drift did not fail closed: active=%q", active)
	}
	driver.mu.Lock()
	driver.failVerify = false
	driver.mu.Unlock()
	if err := g.tick(ctx); err != nil {
		t.Fatal(err)
	}
	obs, err = g.ObserveCascade(ctx, "c1")
	if err != nil || obs == nil || obs.Status != "active" || obs.ActiveExit != "exit-1" {
		t.Fatalf("drift recovery: %+v %v", obs, err)
	}
}
