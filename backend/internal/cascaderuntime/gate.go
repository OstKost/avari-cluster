// Package cascaderuntime implements the local cascade datapath and health
// failover state machine behind RuntimePort ApplyCascade/ObserveCascade.
package cascaderuntime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
)

var ErrInvalidConfig = errors.New("invalid cascade runtime configuration")

// FileConfig is the local runtime configuration for one Entry cascade. Exit
// credentials/endpoints are intentionally absent: the driver receives only
// non-secret exit IDs/interfaces.
type FileConfig struct {
	CascadeID        string         `json:"cascade_id"`
	Protocol         string         `json:"protocol"`
	Policy           cascade.Policy `json:"policy"`
	Exits            []ExitConfig   `json:"exits"`
	DNS              *DNSConfig     `json:"dns,omitempty"`
	DirectIPListFile string         `json:"direct_ip_list_file,omitempty"`
	ClientInterface  string         `json:"client_interface,omitempty"`
}

type TunnelConfig struct {
	Server     string `json:"server,omitempty"`
	Auth       string `json:"auth,omitempty"`
	ServerName string `json:"server_name,omitempty"`
	CAFile     string `json:"ca_file,omitempty"`
	User       string `json:"user,omitempty"`
	Password   string `json:"password,omitempty"`
}

type DNSConfig struct {
	Listen          string `json:"listen"`
	DirectUpstream  string `json:"direct_upstream"`
	CascadeUpstream string `json:"cascade_upstream"`
}

type ExitConfig struct {
	ID        string        `json:"id"`
	Interface string        `json:"interface,omitempty"`
	Gateway   string        `json:"gateway,omitempty"`
	ProbeURL  string        `json:"probe_url"`
	ProbeMark int           `json:"probe_mark,omitempty"`
	Tunnel    *TunnelConfig `json:"tunnel,omitempty"`
}

func validInterfaceName(name string) bool {
	if name == "" || len(name) > 15 || name == "." || name == ".." {
		return false
	}
	for _, r := range name {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.') {
			return false
		}
	}
	return true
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
		if ex.ID == "" || len(ex.ID) > 128 || seen[ex.ID] || ex.ProbeURL == "" {
			return ErrInvalidConfig
		}
		if ex.Tunnel == nil {
			if ex.Interface == "" || len(ex.Interface) > 32 {
				return ErrInvalidConfig
			}
		} else {
			if ex.Tunnel.Server == "" {
				return ErrInvalidConfig
			}
			if c.Protocol == "hy2" && (ex.Tunnel.Auth == "" || ex.Tunnel.ServerName == "" || ex.Tunnel.CAFile == "") {
				return ErrInvalidConfig
			}
			if c.Protocol == "mieru" && (ex.Tunnel.User == "" || ex.Tunnel.Password == "") {
				return ErrInvalidConfig
			}
		}
		seen[ex.ID] = true
	}
	if c.DNS != nil && (c.DNS.Listen == "" || c.DNS.DirectUpstream == "" || c.DNS.CascadeUpstream == "") {
		return ErrInvalidConfig
	}
	if c.DirectIPListFile != "" && (!filepath.IsAbs(c.DirectIPListFile) || filepath.Clean(c.DirectIPListFile) != c.DirectIPListFile) {
		return ErrInvalidConfig
	}
	if c.ClientInterface != "" && !validInterfaceName(c.ClientInterface) {
		return ErrInvalidConfig
	}
	return nil
}

// Driver applies the non-secret datapath state for the active exit.
type Driver interface {
	Apply(ctx context.Context, activeExit string, exit ExitConfig, policy cascade.Policy) error
	FailClosed(ctx context.Context, policy cascade.Policy) error
	Close() error
}

// DatapathVerifier is implemented by drivers that can confirm the installed
// kernel state instead of trusting the last persisted state alone.
type DatapathVerifier interface {
	Verify(ctx context.Context, activeExit string, exit ExitConfig, policy cascade.Policy) error
}

type ProbeFunc func(ctx context.Context, exit ExitConfig, timeout time.Duration) error

// UDPConn is the destination-addressed datagram contract used by protocol
// adapters and exit tunnels.
type UDPConn interface {
	ReadFrom([]byte) (int, string, error)
	WriteTo([]byte, string) (int, error)
	Close() error
}

// Router is the app-level routing contract for proxy protocols (Hy2/Mieru).
type Router interface {
	Route(host string, port uint16, transport string) cascade.Action
	ResolveHost(ctx context.Context, host string) (string, error)
	DialExitTCP(ctx context.Context, host string, port uint16) (net.Conn, error)
	DialExitUDP(ctx context.Context, host string, port uint16) (UDPConn, error)
}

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
	mu       sync.Mutex
	policyMu sync.RWMutex
	policy   cascade.Policy
	cfg      FileConfig
	store    *cascade.SQLiteStore
	driver   Driver
	probe    ProbeFunc
	now      func() time.Time
	latest   *cascade.Config
	state    *cascade.State
	tunnels  map[string]exitTunnel
	dnsConn  *net.UDPConn
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	started  bool
	closed   bool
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
	g := &Gate{cfg: cfg, policy: clonePolicy(cfg.Policy), store: store, probe: defaultProbe, now: time.Now}
	for _, opt := range opts {
		opt(g)
	}
	if g.cfg.Protocol == "hy2" || g.cfg.Protocol == "mieru" {
		g.tunnels = make(map[string]exitTunnel, len(g.cfg.Exits))
		for _, ex := range g.cfg.Exits {
			if ex.Tunnel == nil {
				_ = store.Close()
				return nil, ErrInvalidConfig
			}
			tunnel, err := newExitTunnel(g.cfg.Protocol, *ex.Tunnel)
			if err != nil {
				for _, t := range g.tunnels {
					_ = t.Close()
				}
				_ = store.Close()
				return nil, err
			}
			g.tunnels[ex.ID] = tunnel
		}
		g.probe = g.tunnelProbe
		if g.driver == nil {
			g.driver = noopDriver{}
		}
	} else {
		for i := range g.cfg.Exits {
			if g.cfg.Exits[i].ProbeMark == 0 {
				g.cfg.Exits[i].ProbeMark = defaultProbeMarkBase + i + 1
			}
		}
		if g.driver == nil {
			g.driver = NewLinuxDriver(g.cfg)
		}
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

func clonePolicy(p cascade.Policy) cascade.Policy {
	return cascade.Policy{Version: p.Version, Rules: append([]cascade.Rule(nil), p.Rules...)}
}

func (g *Gate) activePolicy() cascade.Policy {
	g.policyMu.RLock()
	p := g.policy
	g.policyMu.RUnlock()
	if p.Version == 0 {
		return clonePolicy(g.cfg.Policy)
	}
	return clonePolicy(p)
}

func (g *Gate) setPolicy(p cascade.Policy) {
	g.policyMu.Lock()
	g.policy = clonePolicy(p)
	g.policyMu.Unlock()
}

func (g *Gate) policyFor(cfg cascade.Config) cascade.Policy {
	if cfg.Policy != nil {
		return clonePolicy(*cfg.Policy)
	}
	return g.activePolicy()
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
	if cfg.CascadeID != g.cfg.CascadeID || cfg.Protocol != g.cfg.Protocol {
		return cascade.ErrInvalid
	}
	if cfg.Policy != nil {
		if cfg.Policy.Version != cfg.PolicyVersion || cfg.Policy.Validate() != nil {
			return cascade.ErrInvalid
		}
	} else if cfg.PolicyVersion != g.cfg.Policy.Version {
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
	policy := g.policyFor(cfg)
	if next.Status == "active" && next.ActiveExit != "" {
		mapping, ok := g.exitsByID()[next.ActiveExit]
		if !ok {
			failErr := g.driver.FailClosed(ctx, policy)
			g.needsReapply = true
			return errors.Join(cascade.ErrInvalid, failErr, g.markUnavailableLocked(ctx, cfg.CascadeID, "invalid_active_exit"))
		}
		if err := g.driver.Apply(ctx, next.ActiveExit, mapping, policy); err != nil {
			failErr := g.driver.FailClosed(ctx, policy)
			g.needsReapply = true
			return errors.Join(err, failErr, g.markUnavailableLocked(ctx, cfg.CascadeID, "apply_failed"))
		}
	} else {
		if err := g.driver.FailClosed(ctx, policy); err != nil {
			g.needsReapply = true
			return errors.Join(err, g.markUnavailableLocked(ctx, cfg.CascadeID, "fail_closed_failed"))
		}
	}
	if err := g.store.SaveState(ctx, next); err != nil {
		// The datapath changed without a durable confirmation. Fail closed
		// until a later reconciliation can apply and persist it atomically.
		g.needsReapply = true
		return errors.Join(err, g.driver.FailClosed(ctx, policy))
	}
	g.setPolicy(policy)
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
	cfg.ManualExit = ""
	cfg.Force = false
	if err := g.applyConfigLocked(ctx, cfg); err != nil {
		return err
	}
	// Canonicalize legacy rc.1 digests and always persist the reconciled
	// intent so the stored digest matches the state after recovery.
	intent.Digest = cfg.Digest()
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
			if existing.Config.Digest() != digest || !existing.Config.MatchesDigest(existing.Digest) {
				return cascade.ErrOperationConflict
			}
			existing.Digest = digest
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
			if existing.Config.Version == prev.Version && !existing.Config.MatchesDigest(prev.ConfigDigest) {
				return cascade.ErrVersionConflict
			}
			stateMatches = existing.Config.Version == prev.Version && existing.Config.MatchesDigest(prev.ConfigDigest)
		} else if !errors.Is(err, cascade.ErrUnknownOperation) {
			return err
		}
		if !stateMatches {
			if err := g.driver.FailClosed(ctx, g.activePolicy()); err != nil {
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
		if cfg.Version == prev.Version && !cfg.MatchesDigest(prev.ConfigDigest) {
			return cascade.ErrVersionConflict
		}
		if cfg.Version == prev.Version && cfg.MatchesDigest(prev.ConfigDigest) {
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

func (g *Gate) verifyDatapathLocked(ctx context.Context, st cascade.State) error {
	verifier, ok := g.driver.(DatapathVerifier)
	if !ok {
		return nil
	}
	if st.Status == "active" && st.ActiveExit != "" {
		mapping, ok := g.exitsByID()[st.ActiveExit]
		if !ok {
			return ErrInvalidConfig
		}
		return verifier.Verify(ctx, st.ActiveExit, mapping, g.activePolicy())
	}
	if st.Status == "unavailable" || st.Status == "" {
		return verifier.Verify(ctx, "", ExitConfig{}, g.activePolicy())
	}
	return nil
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
	if err := g.verifyDatapathLocked(ctx, st); err != nil {
		failErr := g.driver.FailClosed(ctx, g.activePolicy())
		stateErr := g.markUnavailableLocked(ctx, cascadeID, "datapath_drift")
		g.needsReapply = true
		if updated, loadErr := g.store.LoadState(ctx, cascadeID); loadErr == nil {
			st = updated
			g.state = &st
		}
		if failErr != nil || stateErr != nil {
			return nil, errors.Join(err, failErr, stateErr)
		}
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
		if err := g.driver.FailClosed(ctx, g.activePolicy()); err != nil {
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
		// A persisted intent from an older policy version (or damaged state)
		// must fail closed for this cascade without killing the whole runtime
		// and its other adapters/cascades. Node can apply the new policy.
		g.latest = nil
		g.state = nil
		failErr := g.driver.FailClosed(ctx, g.activePolicy())
		stateErr := g.markUnavailableLocked(ctx, intent.Config.CascadeID, "invalid_config")
		g.needsReapply = failErr != nil || stateErr != nil
		return errors.Join(failErr, stateErr)
	}
	if intent.Status == "Applied" && !startup && !g.needsReapply && g.latest != nil && g.state != nil && g.latest.OperationID == intent.OperationID {
		return nil
	}
	if intent.Digest != intent.Config.Digest() && intent.Config.MatchesDigest(intent.Digest) {
		// Migrate rc.1 intents whose digest included one-shot manual fields.
		intent.Digest = intent.Config.Digest()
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
		if intent.Config.Version == prev.Version && !intent.Config.MatchesDigest(prev.ConfigDigest) {
			g.needsReapply = true
			failErr := g.driver.FailClosed(ctx, g.activePolicy())
			return errors.Join(cascade.ErrVersionConflict, failErr, g.markUnavailableLocked(ctx, intent.Config.CascadeID, "version_conflict"))
		}
		stateMatches = intent.Config.Version == prev.Version && intent.Config.MatchesDigest(prev.ConfigDigest)
	} else if !errors.Is(err, cascade.ErrUnknownOperation) {
		return err
	}
	if intent.Status == "Pending" && !stateMatches {
		// The datapath may have been partially mutated before the crash.
		if err := g.driver.FailClosed(ctx, g.activePolicy()); err != nil {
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
	if err := g.verifyDatapathLocked(ctx, prev); err != nil {
		failErr := g.driver.FailClosed(ctx, g.activePolicy())
		stateErr := g.markUnavailableLocked(ctx, cfg.CascadeID, "datapath_drift")
		g.needsReapply = true
		if updated, loadErr := g.store.LoadState(ctx, cfg.CascadeID); loadErr == nil {
			prev = updated
			g.state = &updated
		} else {
			prev.Status = "unavailable"
			prev.ActiveExit = ""
		}
		if failErr != nil || stateErr != nil {
			return errors.Join(err, failErr, stateErr)
		}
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
		return errors.Join(err, g.driver.FailClosed(ctx, g.activePolicy()))
	}
	g.state = &next
	return nil
}

// Start launches the periodic local health loop. The loop stops with ctx or Close.
func (g *Gate) Start(ctx context.Context) error {
	g.mu.Lock()
	if g.started || g.closed {
		g.mu.Unlock()
		return nil
	}
	g.started = true
	if g.cfg.DNS != nil && g.cfg.DNS.Listen != "" {
		if err := g.startDNS(); err != nil {
			g.started = false
			g.mu.Unlock()
			return fmt.Errorf("cascade dns listen failed: %w", err)
		}
	}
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
	return nil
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
	g.mu.Lock()
	dnsConn := g.dnsConn
	g.dnsConn = nil
	g.mu.Unlock()
	if dnsConn != nil {
		_ = dnsConn.Close()
	}
	g.wg.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	var err error
	if g.driver != nil {
		err = errors.Join(err, g.driver.Close())
	}
	for _, t := range g.tunnels {
		err = errors.Join(err, t.Close())
	}
	if g.store != nil {
		err = errors.Join(err, g.store.Close())
	}
	return err
}

func (g *Gate) tunnelProbe(ctx context.Context, exit ExitConfig, timeout time.Duration) error {
	tunnel := g.tunnels[exit.ID]
	if tunnel == nil {
		return errors.New("exit tunnel is not configured")
	}
	host, port, path, err := parseProbeURL(exit.ProbeURL)
	if err != nil {
		return err
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := tunnel.DialTCP(probeCtx, host, port)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.0\r\nHost: %s\r\nConnection: close\r\n\r\n", path, host); err != nil {
		return err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.Contains(line, " 200 ") && !strings.Contains(line, " 204 ") {
		return fmt.Errorf("probe returned %s", strings.TrimSpace(line))
	}
	return nil
}

func parseProbeURL(raw string) (string, uint16, string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", 0, "", ErrInvalidConfig
	}
	host := u.Hostname()
	portText := u.Port()
	if portText == "" {
		if u.Scheme == "https" {
			portText = "443"
		} else {
			portText = "80"
		}
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, "", ErrInvalidConfig
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	return host, uint16(port), path, nil
}

func flowFor(host string, port uint16, transport string) cascade.Flow {
	f := cascade.Flow{Port: port, Transport: strings.ToLower(transport)}
	trimmed := strings.Trim(host, "[]")
	if ip, err := netip.ParseAddr(trimmed); err == nil {
		f.IP = ip.Unmap()
	} else {
		f.Domain = strings.ToLower(strings.TrimSuffix(trimmed, "."))
	}
	return f
}

// Route evaluates the configured policy for an app-level flow.
func (g *Gate) Route(host string, port uint16, transport string) cascade.Action {
	policy := g.activePolicy()
	return cascade.Route(true, &policy, policy.Version, flowFor(host, port, transport))
}

func (g *Gate) activeExitConfig() (ExitConfig, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state == nil || g.state.Status != "active" || g.state.ActiveExit == "" {
		return ExitConfig{}, cascade.ErrUnhealthyExit
	}
	for _, ex := range g.cfg.Exits {
		if ex.ID == g.state.ActiveExit {
			return ex, nil
		}
	}
	return ExitConfig{}, cascade.ErrUnhealthyExit
}

func (g *Gate) activeTunnel() (string, exitTunnel, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state == nil || g.state.Status != "active" || g.state.ActiveExit == "" {
		return "", nil, cascade.ErrUnhealthyExit
	}
	tunnel := g.tunnels[g.state.ActiveExit]
	if tunnel == nil {
		return "", nil, cascade.ErrUnhealthyExit
	}
	return g.state.ActiveExit, tunnel, nil
}

func (g *Gate) ResolveHost(ctx context.Context, host string) (string, error) {
	return g.resolveHost(ctx, host)
}

func (g *Gate) resolveHost(ctx context.Context, host string) (string, error) {
	trimmed := strings.Trim(host, "[]")
	if ip := net.ParseIP(trimmed); ip != nil {
		return ip.String(), nil
	}
	if g.cfg.DNS != nil && g.cfg.DNS.Listen != "" {
		return g.queryDNS(ctx, trimmed)
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(lookupCtx, "ip", trimmed)
	if err != nil || len(ips) == 0 {
		if err == nil {
			err = errors.New("no address")
		}
		return "", err
	}
	for _, ip := range ips {
		if ip.Unmap().Is4() {
			return ip.Unmap().String(), nil
		}
	}
	return ips[0].Unmap().String(), nil
}

func (g *Gate) queryDNS(ctx context.Context, host string) (string, error) {
	labels := strings.Split(strings.TrimSuffix(host, "."), ".")
	var q []byte
	q = append(q, 0x42, 0x42, 0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00)
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return "", errors.New("invalid DNS name")
		}
		q = append(q, byte(len(label)))
		q = append(q, label...)
	}
	q = append(q, 0x00, 0x00, 0x01, 0x00, 0x01)
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(lookupCtx, "udp4", g.cfg.DNS.Listen)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write(q); err != nil {
		return "", err
	}
	resp := make([]byte, 512)
	n, err := conn.Read(resp)
	if err != nil {
		return "", err
	}
	ips, _ := dnsAnswersA(resp[:n])
	if len(ips) == 0 {
		return "", errors.New("no A record")
	}
	return ips[0].String(), nil
}

func (g *Gate) DialExitTCP(ctx context.Context, host string, port uint16) (net.Conn, error) {
	_, tunnel, err := g.activeTunnel()
	if err != nil {
		return nil, err
	}
	resolved, err := g.resolveHost(ctx, host)
	if err != nil {
		return nil, err
	}
	return tunnel.DialTCP(ctx, resolved, port)
}

type fixedTargetUDP struct {
	UDPConn
	target string
}

func (f *fixedTargetUDP) WriteTo(b []byte, _ string) (int, error) {
	return f.UDPConn.WriteTo(b, f.target)
}

func (g *Gate) DialExitUDP(ctx context.Context, host string, port uint16) (UDPConn, error) {
	_, tunnel, err := g.activeTunnel()
	if err != nil {
		return nil, err
	}
	resolved, err := g.resolveHost(ctx, host)
	if err != nil {
		return nil, err
	}
	conn, err := tunnel.DialUDP(ctx, resolved, port)
	if err != nil {
		return nil, err
	}
	return &fixedTargetUDP{UDPConn: conn, target: net.JoinHostPort(resolved, strconv.Itoa(int(port)))}, nil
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
