// Package cascaderuntime implements the local cascade datapath and health
// failover state machine behind RuntimePort ApplyCascade/ObserveCascade.
package cascaderuntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
)

var ErrInvalidConfig = errors.New("invalid cascade runtime configuration")

// FileConfig is the local runtime configuration for one Entry cascade. Exit
// credentials/endpoints are intentionally absent: the driver receives only
// non-secret exit IDs/interfaces.
type FileConfig struct {
	CascadeID string         `json:"cascade_id"`
	Protocol  string         `json:"protocol"`
	Policy    cascade.Policy `json:"policy"`
	Exits     []ExitConfig   `json:"exits"`
}

type ExitConfig struct {
	ID        string `json:"id"`
	Interface string `json:"interface"`
	Gateway   string `json:"gateway,omitempty"`
	ProbeURL  string `json:"probe_url"`
	ProbeMark int    `json:"probe_mark,omitempty"`
}

func (c FileConfig) Validate() error {
	if c.CascadeID == "" || len(c.CascadeID) > 128 || c.Protocol == "" || c.Policy.Validate() != nil || len(c.Exits) == 0 {
		return ErrInvalidConfig
	}
	switch c.Protocol {
	case "awg", "hy2", "mieru":
	default:
		return ErrInvalidConfig
	}
	seen := map[string]bool{}
	for _, ex := range c.Exits {
		if ex.ID == "" || len(ex.ID) > 128 || ex.Interface == "" || len(ex.Interface) > 32 || seen[ex.ID] || ex.ProbeURL == "" {
			return ErrInvalidConfig
		}
		seen[ex.ID] = true
	}
	return nil
}

// Driver applies the non-secret datapath state for the active exit.
type Driver interface {
	Apply(ctx context.Context, activeExit string, exit ExitConfig, policy cascade.Policy) error
	FailClosed(ctx context.Context, policy cascade.Policy) error
	Close() error
}

type ProbeFunc func(ctx context.Context, exit ExitConfig, timeout time.Duration) error

type Option func(*Gate)

func WithDriver(d Driver) Option   { return func(g *Gate) { g.driver = d } }
func WithProbe(p ProbeFunc) Option { return func(g *Gate) { g.probe = p } }
func WithNow(fn func() time.Time) Option {
	return func(g *Gate) {
		if fn != nil {
			g.now = fn
		}
	}
}

type Gate struct {
	mu      sync.Mutex
	cfg     FileConfig
	store   *cascade.SQLiteStore
	driver  Driver
	probe   ProbeFunc
	now     func() time.Time
	latest  *cascade.Config
	state   *cascade.State
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	started bool
	closed  bool
	// needsReapply marks a datapath whose last apply or confirmation failed.
	needsReapply bool
}

func Open(path string, cfg FileConfig, opts ...Option) (*Gate, error) {
	if path == "" || cfg.Validate() != nil {
		return nil, ErrInvalidConfig
	}
	store, err := cascade.OpenSQLiteStore(path)
	if err != nil {
		return nil, err
	}
	g := &Gate{cfg: cfg, store: store, probe: defaultProbe, now: time.Now}
	for _, opt := range opts {
		opt(g)
	}
	for i := range g.cfg.Exits {
		if g.cfg.Exits[i].ProbeMark == 0 {
			g.cfg.Exits[i].ProbeMark = defaultProbeMarkBase + i + 1
		}
	}
	if g.driver == nil {
		g.driver = NewLinuxDriver(g.cfg)
	}
	// Until a versioned cascade configuration is confirmed, cascade traffic
	// must fail closed; Direct rules remain unmarked.
	if err := g.driver.FailClosed(context.Background(), cfg.Policy); err != nil {
		_ = g.driver.Close()
		_ = store.Close()
		return nil, fmt.Errorf("initial cascade fail-closed: %w", err)
	}
	return g, nil
}

func (g *Gate) exitsByID() map[string]ExitConfig {
	out := make(map[string]ExitConfig, len(g.cfg.Exits))
	for _, ex := range g.cfg.Exits {
		out[ex.ID] = ex
	}
	return out
}

func (g *Gate) validateConfig(cfg cascade.Config) error {
	if cfg.Validate() != nil {
		return cascade.ErrInvalid
	}
	if cfg.CascadeID != g.cfg.CascadeID || cfg.Protocol != g.cfg.Protocol || cfg.PolicyVersion != g.cfg.Policy.Version {
		return cascade.ErrInvalid
	}
	known := g.exitsByID()
	for _, ex := range cfg.Exits {
		if _, ok := known[ex.ID]; !ok {
			return cascade.ErrInvalid
		}
	}
	return nil
}

func (g *Gate) probeAll(ctx context.Context, cfg cascade.Config) []cascade.HealthResult {
	known := g.exitsByID()
	results := make([]cascade.HealthResult, len(cfg.Exits))
	var wg sync.WaitGroup
	for i, ex := range cfg.Exits {
		mapping, ok := known[ex.ID]
		if !ok {
			results[i] = cascade.HealthResult{ExitID: ex.ID, Healthy: false, At: g.now(), Error: "unknown exit"}
			continue
		}
		wg.Add(1)
		go func(i int, mapping ExitConfig) {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, cfg.Health.Timeout)
			defer cancel()
			err := g.probe(probeCtx, mapping, cfg.Health.Timeout)
			results[i] = cascade.HealthResult{ExitID: mapping.ID, Healthy: err == nil, At: g.now(), Error: errorString(err)}
		}(i, mapping)
	}
	wg.Wait()
	return results
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// markUnavailableLocked fails the datapath closed and records the last known
// state as unavailable so observation never reports an active path that is no
// longer installed. With no prior state observation stays absent (unknown).
func (g *Gate) markUnavailableLocked(ctx context.Context, cascadeID, reason string) error {
	prev, err := g.store.LoadState(ctx, cascadeID)
	if errors.Is(err, cascade.ErrUnknownOperation) {
		g.needsReapply = true
		return nil
	}
	if err != nil {
		g.needsReapply = true
		return err
	}
	now := g.now()
	prev.ActiveExit = ""
	prev.Status = "unavailable"
	prev.UpdatedAt = now
	prev.LastSwitchAt = &now
	prev.LastSwitchReason = reason
	if err := g.store.SaveState(ctx, prev); err != nil {
		g.needsReapply = true
		return err
	}
	return nil
}

func (g *Gate) applyStateLocked(ctx context.Context, cfg cascade.Config, next cascade.State) error {
	if next.Status == "active" && next.ActiveExit != "" {
		mapping, ok := g.exitsByID()[next.ActiveExit]
		if !ok {
			failErr := g.driver.FailClosed(ctx, g.cfg.Policy)
			g.needsReapply = true
			return errors.Join(cascade.ErrInvalid, failErr, g.markUnavailableLocked(ctx, cfg.CascadeID, "invalid_active_exit"))
		}
		if err := g.driver.Apply(ctx, next.ActiveExit, mapping, g.cfg.Policy); err != nil {
			failErr := g.driver.FailClosed(ctx, g.cfg.Policy)
			g.needsReapply = true
			return errors.Join(err, failErr, g.markUnavailableLocked(ctx, cfg.CascadeID, "apply_failed"))
		}
	} else {
		if err := g.driver.FailClosed(ctx, g.cfg.Policy); err != nil {
			g.needsReapply = true
			return errors.Join(err, g.markUnavailableLocked(ctx, cfg.CascadeID, "fail_closed_failed"))
		}
	}
	if err := g.store.SaveState(ctx, next); err != nil {
		// The datapath changed without a durable confirmation. Fail closed
		// until a later reconciliation can apply and persist it atomically.
		g.needsReapply = true
		return errors.Join(err, g.driver.FailClosed(ctx, g.cfg.Policy))
	}
	g.needsReapply = false
	return nil
}

func (g *Gate) evaluateConfigLocked(ctx context.Context, cfg cascade.Config) (cascade.State, error) {
	var prev cascade.State
	if loaded, err := g.store.LoadState(ctx, cfg.CascadeID); err == nil {
		prev = loaded
	} else if !errors.Is(err, cascade.ErrUnknownOperation) {
		return cascade.State{}, err
	}
	results := g.probeAll(ctx, cfg)
	return cascade.Evaluate(cfg, prev, results, g.now())
}

func (g *Gate) applyConfigLocked(ctx context.Context, cfg cascade.Config) error {
	next, err := g.evaluateConfigLocked(ctx, cfg)
	if err != nil {
		return err
	}
	if err := g.applyStateLocked(ctx, cfg, next); err != nil {
		return err
	}
	g.latest = &cfg
	g.state = &next
	return nil
}

func (g *Gate) recoverIntent(ctx context.Context, intent cascade.Intent) error {
	cfg := intent.Config
	if cfg.ManualExit != "" {
		cfg.ManualExit = ""
		cfg.Force = false
	}
	if err := g.applyConfigLocked(ctx, cfg); err != nil {
		return err
	}
	if intent.Status == "Applied" {
		return nil
	}
	intent.Status = "Applied"
	if g.state != nil {
		intent.State = g.state
	}
	return g.store.SaveIntent(ctx, intent)
}

// ApplyCascade persists intent before changing the datapath and confirms only
// after the active exit has been applied and the state saved.
func (g *Gate) ApplyCascade(ctx context.Context, operationID string, cfg cascade.Config) error {
	if operationID == "" || operationID != cfg.OperationID {
		return cascade.ErrInvalid
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return ErrInvalidConfig
	}
	if err := g.validateConfig(cfg); err != nil {
		return err
	}
	digest := cfg.Digest()
	if existing, err := g.store.GetIntent(ctx, operationID); err == nil {
		if existing.Digest != digest {
			return cascade.ErrOperationConflict
		}
		if existing.Status == "Applied" && existing.State != nil {
			return nil
		}
		if err := g.validateConfig(existing.Config); err != nil {
			return err
		}
		stateMatches := false
		if prev, err := g.store.LoadState(ctx, existing.Config.CascadeID); err == nil {
			if existing.Config.Version < prev.Version {
				return cascade.ErrStaleVersion
			}
			if existing.Config.Version == prev.Version && prev.ConfigDigest != existing.Digest {
				return cascade.ErrVersionConflict
			}
			stateMatches = existing.Config.Version == prev.Version && prev.ConfigDigest == existing.Digest
		} else if !errors.Is(err, cascade.ErrUnknownOperation) {
			return err
		}
		if !stateMatches {
			if err := g.driver.FailClosed(ctx, g.cfg.Policy); err != nil {
				g.needsReapply = true
				return err
			}
		}
		if err := g.recoverIntent(ctx, existing); err != nil {
			return err
		}
		return nil
	} else if !errors.Is(err, cascade.ErrUnknownOperation) {
		return err
	}
	if prev, err := g.store.LoadState(ctx, cfg.CascadeID); err == nil {
		if cfg.Version < prev.Version {
			return cascade.ErrStaleVersion
		}
		if cfg.Version == prev.Version && prev.ConfigDigest != digest {
			return cascade.ErrVersionConflict
		}
		if cfg.Version == prev.Version && prev.ConfigDigest == digest {
			g.latest = &cfg
			g.state = &prev
			return nil
		}
	} else if !errors.Is(err, cascade.ErrUnknownOperation) {
		return err
	}
	// Validate and probe before recording an intent so deterministic refusals
	// (for example an unhealthy manual exit) never become pending work.
	next, err := g.evaluateConfigLocked(ctx, cfg)
	if err != nil {
		return err
	}
	intent := cascade.Intent{OperationID: cfg.OperationID, Digest: digest, Status: "Pending", Config: cfg}
	if err := g.store.SaveIntent(ctx, intent); err != nil {
		return err
	}
	if err := g.applyStateLocked(ctx, cfg, next); err != nil {
		return err
	}
	g.latest = &cfg
	g.state = &next
	intent.Status = "Applied"
	intent.State = &next
	return g.store.SaveIntent(ctx, intent)
}

// ObserveCascade returns the last confirmed runtime state without secrets.
func (g *Gate) ObserveCascade(ctx context.Context, cascadeID string) (*cascade.Observation, error) {
	if cascadeID == "" {
		return nil, cascade.ErrInvalid
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	st, err := g.store.LoadState(ctx, cascadeID)
	if errors.Is(err, cascade.ErrUnknownOperation) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	obs := observationFromState(st)
	obs.ObservedAt = g.now()
	return &obs, nil
}

func observationFromState(st cascade.State) cascade.Observation {
	return cascade.Observation{CascadeID: st.CascadeID, Version: st.Version, PolicyVersion: st.PolicyVersion, ActiveExit: st.ActiveExit, Status: st.Status, Exits: st.Exits, LastSwitchAt: st.LastSwitchAt, LastSwitchReason: st.LastSwitchReason, OperationID: st.OperationID, ObservedAt: st.UpdatedAt}
}

// Recover reconciles durable intents, including a pending intent left by a
// crash, with the local datapath. A clean restart starts fail-closed; a
// periodic recovery with unchanged state leaves the confirmed datapath alone.
func (g *Gate) Recover(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return ErrInvalidConfig
	}
	startup := g.latest == nil && g.state == nil
	if startup || g.needsReapply {
		if err := g.driver.FailClosed(ctx, g.cfg.Policy); err != nil {
			g.needsReapply = true
			return err
		}
		g.needsReapply = false
	}
	intent, err := g.store.LatestIntent(ctx, g.cfg.CascadeID)
	if errors.Is(err, cascade.ErrUnknownOperation) {
		if startup {
			g.latest = nil
			g.state = nil
		}
		return nil
	}
	if err != nil {
		return err
	}
	if err := g.validateConfig(intent.Config); err != nil {
		g.latest = nil
		g.state = nil
		failErr := g.driver.FailClosed(ctx, g.cfg.Policy)
		stateErr := g.markUnavailableLocked(ctx, intent.Config.CascadeID, "invalid_config")
		g.needsReapply = failErr != nil || stateErr != nil
		return errors.Join(err, failErr, stateErr)
	}
	if intent.Status == "Applied" && !startup && !g.needsReapply && g.latest != nil && g.state != nil && g.latest.OperationID == intent.OperationID {
		return nil
	}
	stateMatches := false
	if prev, err := g.store.LoadState(ctx, intent.Config.CascadeID); err == nil {
		if intent.Config.Version < prev.Version {
			if startup {
				return cascade.ErrStaleVersion
			}
			// A stale pending row must never downgrade a newer confirmed state.
			return nil
		}
		if intent.Config.Version == prev.Version && prev.ConfigDigest != intent.Digest {
			g.needsReapply = true
			failErr := g.driver.FailClosed(ctx, g.cfg.Policy)
			return errors.Join(cascade.ErrVersionConflict, failErr, g.markUnavailableLocked(ctx, intent.Config.CascadeID, "version_conflict"))
		}
		stateMatches = intent.Config.Version == prev.Version && prev.ConfigDigest == intent.Digest
	} else if !errors.Is(err, cascade.ErrUnknownOperation) {
		return err
	}
	if intent.Status == "Pending" && !stateMatches {
		// The datapath may have been partially mutated before the crash.
		if err := g.driver.FailClosed(ctx, g.cfg.Policy); err != nil {
			g.needsReapply = true
			return err
		}
		g.needsReapply = false
	}
	return g.recoverIntent(ctx, intent)
}

// tick probes exits, evaluates sticky failover and switches the datapath when
// the active exit or status changes. It never consults Collector.
func (g *Gate) tick(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.latest == nil {
		return nil
	}
	cfg := *g.latest
	cfg.ManualExit = ""
	cfg.Force = false
	prev := cascade.State{}
	if g.state != nil {
		prev = *g.state
	}
	results := g.probeAll(ctx, cfg)
	next, err := cascade.Evaluate(cfg, prev, results, g.now())
	if err != nil {
		return err
	}
	changed := next.ActiveExit != prev.ActiveExit || next.Status != prev.Status || prev.Status == "" || g.needsReapply
	if changed {
		if err := g.applyStateLocked(ctx, cfg, next); err != nil {
			return err
		}
	} else if err := g.store.SaveState(ctx, next); err != nil {
		g.needsReapply = true
		return errors.Join(err, g.driver.FailClosed(ctx, g.cfg.Policy))
	}
	g.state = &next
	return nil
}

// Start launches the periodic local health loop. The loop stops with ctx or Close.
func (g *Gate) Start(ctx context.Context) {
	g.mu.Lock()
	if g.started || g.closed {
		g.mu.Unlock()
		return
	}
	g.started = true
	loopCtx, cancel := context.WithCancel(ctx)
	g.cancel = cancel
	g.mu.Unlock()
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		var last time.Time
		for {
			select {
			case <-loopCtx.Done():
				return
			case now := <-ticker.C:
				g.mu.Lock()
				var interval time.Duration
				if g.latest != nil {
					interval = g.latest.Health.Interval
				}
				g.mu.Unlock()
				if interval <= 0 || now.Sub(last) < interval {
					continue
				}
				last = now
				if err := g.tick(loopCtx); err != nil {
					// Keep the last confirmed state; next tick retries.
					continue
				}
			}
		}
	}()
}

func (g *Gate) Close() error {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return nil
	}
	g.closed = true
	cancel := g.cancel
	g.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	g.wg.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	var err error
	if g.driver != nil {
		err = errors.Join(err, g.driver.Close())
	}
	if g.store != nil {
		err = errors.Join(err, g.store.Close())
	}
	return err
}

func ParseConfig(raw []byte) (FileConfig, error) {
	var cfg FileConfig
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, err
	}
	if dec.Decode(new(any)) == nil {
		return cfg, ErrInvalidConfig
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func LoadFile(path string) (FileConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return FileConfig{}, err
	}
	return ParseConfig(raw)
}
