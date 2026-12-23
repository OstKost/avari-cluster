// Package cascade implements ADR-036 data plane policy: versioned split
// routing, sticky failover without failback, fail closed and the
// ApplyCascade/ObserveCascade engine. Secrets are never part of this model.
package cascade

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrInvalid           = errors.New("invalid cascade input")
	ErrStaleVersion      = errors.New("stale cascade version")
	ErrVersionConflict   = errors.New("cascade version conflict")
	ErrOperationConflict = errors.New("cascade operation ID conflict")
	ErrUnconfirmed       = errors.New("cascade state not confirmed by observation")
	ErrUnhealthyExit     = errors.New("manual exit is not enabled and healthy")
	ErrUnknownOperation  = errors.New("cascade operation not found")
)

type Action string

const (
	Direct  Action = "Direct"
	Cascade Action = "Cascade"
)

type Rule struct {
	Kind   string `json:"kind"` // domain, domain-suffix, ip-cidr, port, transport
	Value  string `json:"value"`
	Action Action `json:"action"`
}

type Policy struct {
	Version uint64 `json:"version"`
	Rules   []Rule `json:"rules"`
}

type Flow struct {
	Domain    string     `json:"domain,omitempty"`
	IP        netip.Addr `json:"ip,omitempty"`
	Port      uint16     `json:"port,omitempty"`
	Transport string     `json:"transport,omitempty"` // tcp or udp
	DNS       bool       `json:"dns,omitempty"`
}

func validIdentifier(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// Validate rejects unknown rule kinds/actions and malformed matchers. Invalid
// or unsupported policy never silently becomes Direct.
func (p Policy) Validate() error {
	if p.Version == 0 || len(p.Rules) > 1024 {
		return ErrInvalid
	}
	for _, r := range p.Rules {
		if r.Action != Direct && r.Action != Cascade {
			return ErrInvalid
		}
		switch r.Kind {
		case "domain-suffix", "domain":
			v := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(r.Value), "."))
			if !validDomain(v) {
				return ErrInvalid
			}
		case "ip-cidr":
			prefix, err := netip.ParsePrefix(strings.TrimSpace(r.Value))
			if err != nil || prefix.Masked() != prefix || prefix.Addr().Zone() != "" || prefix.Addr().Is4In6() {
				return ErrInvalid
			}
		case "port":
			if _, _, err := parsePortRange(r.Value); err != nil {
				return ErrInvalid
			}
		case "transport":
			v := strings.ToLower(strings.TrimSpace(r.Value))
			if v != "tcp" && v != "udp" {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}

func validDomain(value string) bool {
	if value == "" || len(value) > 253 {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
				return false
			}
		}
	}
	return true
}

func parsePortRange(value string) (uint16, uint16, error) {
	value = strings.TrimSpace(value)
	if lo, hi, ok := strings.Cut(value, "-"); ok {
		a, err1 := strconv.Atoi(lo)
		b, err2 := strconv.Atoi(hi)
		if err1 != nil || err2 != nil || a < 1 || b > 65535 || a > b {
			return 0, 0, ErrInvalid
		}
		return uint16(a), uint16(b), nil
	}
	a, err := strconv.Atoi(value)
	if err != nil || a < 1 || a > 65535 {
		return 0, 0, ErrInvalid
	}
	return uint16(a), uint16(a), nil
}

// Match returns the first matching rule action or the safe default Cascade.
// Invalid policy or malformed flow fails closed to Cascade.
func (p Policy) Match(f Flow) Action {
	if p.Validate() != nil {
		return Cascade
	}
	domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(f.Domain), "."))
	transport := strings.ToLower(strings.TrimSpace(f.Transport))
	for _, r := range p.Rules {
		switch r.Kind {
		case "domain-suffix":
			suffix := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(r.Value), "."))
			if domain != "" && (domain == suffix || strings.HasSuffix(domain, "."+suffix)) {
				return r.Action
			}
		case "domain":
			exact := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(r.Value), "."))
			if domain != "" && domain == exact {
				return r.Action
			}
		case "ip-cidr":
			prefix, err := netip.ParsePrefix(strings.TrimSpace(r.Value))
			if err != nil {
				return Cascade
			}
			if f.IP.IsValid() && prefix.Contains(f.IP.Unmap()) {
				return r.Action
			}
		case "port":
			lo, hi, err := parsePortRange(r.Value)
			if err != nil {
				return Cascade
			}
			if f.Port >= lo && f.Port <= hi {
				return r.Action
			}
		case "transport":
			if transport != "" && strings.ToLower(strings.TrimSpace(r.Value)) == transport {
				return r.Action
			}
		}
	}
	return Cascade
}

// Route applies the fail-closed profile binding: unknown profile or missing
// policy version cannot yield Direct.
func Route(profileKnown bool, policy *Policy, profilePolicyVersion uint64, flow Flow) Action {
	if !profileKnown || policy == nil || profilePolicyVersion == 0 || policy.Version != profilePolicyVersion || policy.Validate() != nil {
		return Cascade
	}
	return policy.Match(flow)
}

type HealthConfig struct {
	Interval           time.Duration `json:"interval"`
	Timeout            time.Duration `json:"timeout"`
	UnhealthyThreshold int           `json:"unhealthy_threshold"`
	HealthyThreshold   int           `json:"healthy_threshold"`
	Cooldown           time.Duration `json:"cooldown"`
}

func DefaultHealthConfig() HealthConfig {
	return HealthConfig{Interval: 5 * time.Second, Timeout: 2 * time.Second, UnhealthyThreshold: 3, HealthyThreshold: 2, Cooldown: 30 * time.Second}
}

type Exit struct {
	ID       string `json:"id"`
	Priority int    `json:"priority"`
	Enabled  bool   `json:"enabled"`
}

type Config struct {
	OperationID   string       `json:"operation_id"`
	CascadeID     string       `json:"cascade_id"`
	Version       uint64       `json:"version"`
	PolicyVersion uint64       `json:"policy_version"`
	Protocol      string       `json:"protocol"`
	Exits         []Exit       `json:"exits"`
	Health        HealthConfig `json:"health"`
	ManualExit    string       `json:"manual_exit,omitempty"`
	Force         bool         `json:"force,omitempty"`
	Policy        *Policy      `json:"policy,omitempty"`
}

func (c Config) Validate() error {
	if !validIdentifier(c.OperationID) || !validIdentifier(c.CascadeID) || c.Version == 0 || c.PolicyVersion == 0 || len(c.Exits) == 0 || len(c.Exits) > 256 {
		return ErrInvalid
	}
	switch c.Protocol {
	case "awg", "hy2", "mieru":
	default:
		return ErrInvalid
	}
	if c.Health.Interval <= 0 || c.Health.Timeout <= 0 || c.Health.Timeout > c.Health.Interval || c.Health.UnhealthyThreshold < 1 || c.Health.HealthyThreshold < 1 || c.Health.Cooldown < 0 {
		return ErrInvalid
	}
	if c.Policy != nil && (c.Policy.Validate() != nil || c.Policy.Version != c.PolicyVersion) {
		return ErrInvalid
	}
	seen := map[string]bool{}
	enabled := 0
	for _, e := range c.Exits {
		if !validIdentifier(e.ID) || e.Priority < 1 || seen[e.ID] {
			return ErrInvalid
		}
		seen[e.ID] = true
		if e.Enabled {
			enabled++
		}
	}
	if enabled == 0 {
		return ErrInvalid
	}
	if c.Force && c.ManualExit == "" {
		return ErrInvalid
	}
	if c.ManualExit != "" && !seen[c.ManualExit] {
		return ErrInvalid
	}
	return nil
}

// Digest binds the persistent semantic fields of a cascade version. One-shot
// manual switch directives (ManualExit/Force) are deliberately excluded: the
// version number already identifies the switch, and recovery/tick clear these
// directives before evaluating the persistent configuration. Including them
// here made the stored state digest diverge from the applied intent digest
// after a manual exit switch, breaking runtime restarts with version conflict.
func (c Config) Digest() string {
	cp := c
	cp.ManualExit = ""
	cp.Force = false
	// Operation ID is included because the same operation ID with different
	// content is a conflict.
	raw, _ := json.Marshal(cp)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func digestRaw(c Config) string {
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// LegacyDigests returns digests written by rc.1 that included the one-shot
// switch fields, including the variant produced after a health tick cleared
// them from the persisted config. It exists only to migrate stored databases.
func (c Config) LegacyDigests() []string {
	full := digestRaw(c)
	stripped := c
	stripped.ManualExit = ""
	stripped.Force = false
	without := digestRaw(stripped)
	if without == full {
		return []string{full}
	}
	return []string{full, without}
}

// MatchesDigest accepts the canonical digest and legacy rc.1 digests so
// existing cascade databases migrate without manual edits.
func (c Config) MatchesDigest(stored string) bool {
	if stored == c.Digest() {
		return true
	}
	for _, legacy := range c.LegacyDigests() {
		if stored == legacy {
			return true
		}
	}
	return false
}

type ExitState struct {
	ID                   string     `json:"id"`
	Priority             int        `json:"priority"`
	Enabled              bool       `json:"enabled"`
	Healthy              bool       `json:"healthy"`
	LastChecked          *time.Time `json:"last_checked,omitempty"`
	ConsecutiveFailures  int        `json:"consecutive_failures"`
	ConsecutiveSuccesses int        `json:"consecutive_successes"`
	CooldownUntil        *time.Time `json:"cooldown_until,omitempty"`
	LastError            string     `json:"last_error,omitempty"`
}

type State struct {
	CascadeID        string      `json:"cascade_id"`
	Version          uint64      `json:"version"`
	PolicyVersion    uint64      `json:"policy_version"`
	Protocol         string      `json:"protocol"`
	ConfigDigest     string      `json:"config_digest"`
	ActiveExit       string      `json:"active_exit,omitempty"`
	Status           string      `json:"status"`
	Exits            []ExitState `json:"exits"`
	LastSwitchAt     *time.Time  `json:"last_switch_at,omitempty"`
	LastSwitchReason string      `json:"last_switch_reason,omitempty"`
	OperationID      string      `json:"operation_id,omitempty"`
	UpdatedAt        time.Time   `json:"updated_at"`
}

type Observation struct {
	CascadeID        string      `json:"cascade_id"`
	Version          uint64      `json:"version"`
	PolicyVersion    uint64      `json:"policy_version"`
	ActiveExit       string      `json:"active_exit,omitempty"`
	Status           string      `json:"status"` // active, unavailable, unknown
	Exits            []ExitState `json:"exits"`
	LastSwitchAt     *time.Time  `json:"last_switch_at,omitempty"`
	LastSwitchReason string      `json:"last_switch_reason,omitempty"`
	OperationID      string      `json:"operation_id,omitempty"`
	ObservedAt       time.Time   `json:"observed_at"`
}

type HealthResult struct {
	ExitID  string
	Healthy bool
	At      time.Time
	Error   string
}

// Evaluate updates local exit health and selects the active exit. It is a
// purely local function: no Collector or external probe is consulted.
// Sticky failover never returns to a recovered higher-priority exit.
func Evaluate(cfg Config, prev State, results []HealthResult, now time.Time) (State, error) {
	if cfg.Validate() != nil {
		return State{}, ErrInvalid
	}
	state := prev
	state.CascadeID = cfg.CascadeID
	state.Version = cfg.Version
	state.PolicyVersion = cfg.PolicyVersion
	state.Protocol = cfg.Protocol
	state.ConfigDigest = cfg.Digest()
	state.OperationID = cfg.OperationID
	state.UpdatedAt = now
	byID := map[string]*ExitState{}
	state.Exits = make([]ExitState, 0, len(cfg.Exits))
	for _, e := range cfg.Exits {
		es := ExitState{ID: e.ID, Priority: e.Priority, Enabled: e.Enabled}
		state.Exits = append(state.Exits, es)
	}
	// Preserve previous health counters for exits that remain in the pool.
	prevByID := map[string]ExitState{}
	for _, e := range prev.Exits {
		prevByID[e.ID] = e
	}
	for i := range state.Exits {
		if old, ok := prevByID[state.Exits[i].ID]; ok {
			state.Exits[i].Healthy = old.Healthy
			state.Exits[i].LastChecked = old.LastChecked
			state.Exits[i].ConsecutiveFailures = old.ConsecutiveFailures
			state.Exits[i].ConsecutiveSuccesses = old.ConsecutiveSuccesses
			state.Exits[i].CooldownUntil = old.CooldownUntil
			state.Exits[i].LastError = old.LastError
		}
		byID[state.Exits[i].ID] = &state.Exits[i]
	}
	for _, r := range results {
		es, ok := byID[r.ExitID]
		if !ok {
			continue
		}
		at := r.At
		if at.IsZero() {
			at = now
		}
		es.LastChecked = &at
		if r.Healthy {
			es.ConsecutiveSuccesses++
			es.ConsecutiveFailures = 0
			if es.ConsecutiveSuccesses >= cfg.Health.HealthyThreshold {
				es.Healthy = true
				es.LastError = ""
			}
		} else {
			es.ConsecutiveFailures++
			es.ConsecutiveSuccesses = 0
			es.LastError = r.Error
			if es.ConsecutiveFailures >= cfg.Health.UnhealthyThreshold {
				if es.Healthy || es.ID == state.ActiveExit {
					until := now.Add(cfg.Health.Cooldown)
					es.CooldownUntil = &until
				}
				es.Healthy = false
			}
		}
	}
	// Manual switch is a versioned operation. Without Force it requires an
	// enabled and healthy exit; Force is explicit and audited by the caller.
	if cfg.ManualExit != "" {
		es := byID[cfg.ManualExit]
		if es == nil || !es.Enabled || (!cfg.Force && !es.Healthy) {
			return State{}, ErrUnhealthyExit
		}
		reason := "manual"
		if cfg.Force {
			reason = "manual_force"
		}
		if state.ActiveExit != cfg.ManualExit {
			state.LastSwitchAt = &now
			state.LastSwitchReason = reason
		}
		state.ActiveExit = cfg.ManualExit
		state.Status = "active"
		return state, nil
	}
	// Sticky: keep a healthy active exit even if a higher priority recovered.
	if state.ActiveExit != "" {
		if es := byID[state.ActiveExit]; es != nil && es.Enabled && es.Healthy {
			state.Status = "active"
			return state, nil
		}
	}
	// Select healthy enabled exit by priority, deterministic by ID; skip exits
	// still in cooldown.
	candidates := make([]ExitState, 0, len(state.Exits))
	for _, e := range state.Exits {
		if !e.Enabled || !e.Healthy {
			continue
		}
		if e.CooldownUntil != nil && now.Before(*e.CooldownUntil) {
			continue
		}
		candidates = append(candidates, e)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Priority != candidates[j].Priority {
			return candidates[i].Priority < candidates[j].Priority
		}
		return candidates[i].ID < candidates[j].ID
	})
	if len(candidates) == 0 {
		state.ActiveExit = ""
		state.Status = "unavailable"
		state.LastSwitchAt = &now
		state.LastSwitchReason = "fail_closed_no_healthy_exit"
		return state, nil
	}
	chosen := candidates[0].ID
	if chosen != state.ActiveExit {
		state.LastSwitchAt = &now
		state.LastSwitchReason = "failover"
	}
	state.ActiveExit = chosen
	state.Status = "active"
	return state, nil
}

type Intent struct {
	OperationID string `json:"operation_id"`
	Digest      string `json:"digest"`
	Status      string `json:"status"` // Pending or Applied
	Config      Config `json:"config"`
	State       *State `json:"state,omitempty"`
}

type Store interface {
	SaveIntent(context.Context, Intent) error
	GetIntent(context.Context, string) (Intent, error)
	SaveState(context.Context, State) error
	LoadState(context.Context, string) (State, error)
}

type MemoryStore struct {
	mu      sync.Mutex
	intents map[string]Intent
	states  map[string]State
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{intents: map[string]Intent{}, states: map[string]State{}}
}
func (s *MemoryStore) SaveIntent(_ context.Context, in Intent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.intents[in.OperationID] = in
	return nil
}
func (s *MemoryStore) GetIntent(_ context.Context, id string) (Intent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, ok := s.intents[id]
	if !ok {
		return Intent{}, ErrUnknownOperation
	}
	return in, nil
}
func (s *MemoryStore) SaveState(_ context.Context, st State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.states[st.CascadeID] = st
	return nil
}
func (s *MemoryStore) LoadState(_ context.Context, id string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.states[id]
	if !ok {
		return State{}, ErrUnknownOperation
	}
	return st, nil
}

type SQLiteStore struct{ db *sql.DB }

func OpenSQLiteStore(path string) (*SQLiteStore, error) {
	if path == "" {
		return nil, ErrInvalid
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := &url.URL{Scheme: "file", Path: abs}
	q := uri.Query()
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(FULL)")
	uri.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS cascade_intents(
		operation_id TEXT PRIMARY KEY NOT NULL,
		digest TEXT NOT NULL,
		status TEXT NOT NULL,
		intent_json TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS cascade_states(
		cascade_id TEXT PRIMARY KEY NOT NULL,
		state_json TEXT NOT NULL
	);`); err != nil {
		db.Close()
		return nil, err
	}
	return &SQLiteStore{db: db}, nil
}
func (s *SQLiteStore) Close() error { return s.db.Close() }
func (s *SQLiteStore) SaveIntent(ctx context.Context, in Intent) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO cascade_intents(operation_id,digest,status,intent_json) VALUES(?,?,?,?)
		ON CONFLICT(operation_id) DO UPDATE SET digest=excluded.digest,status=excluded.status,intent_json=excluded.intent_json`,
		in.OperationID, in.Digest, in.Status, string(raw))
	return err
}
func (s *SQLiteStore) GetIntent(ctx context.Context, id string) (Intent, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT intent_json FROM cascade_intents WHERE operation_id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Intent{}, ErrUnknownOperation
	}
	if err != nil {
		return Intent{}, err
	}
	var in Intent
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return Intent{}, err
	}
	return in, nil
}
func (s *SQLiteStore) SaveState(ctx context.Context, st State) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO cascade_states(cascade_id,state_json) VALUES(?,?)
		ON CONFLICT(cascade_id) DO UPDATE SET state_json=excluded.state_json`, st.CascadeID, string(raw))
	return err
}

// LatestAppliedIntent returns the most recent applied intent for a cascade ID.
func (s *SQLiteStore) LatestAppliedIntent(ctx context.Context, cascadeID string) (Intent, error) {
	intent, err := s.latestIntent(ctx, cascadeID, true)
	return intent, err
}

// LatestIntent returns the most recently recorded intent for a cascade ID,
// including a pending intent that may not have reached the datapath yet.
func (s *SQLiteStore) LatestIntent(ctx context.Context, cascadeID string) (Intent, error) {
	return s.latestIntent(ctx, cascadeID, false)
}

func (s *SQLiteStore) latestIntent(ctx context.Context, cascadeID string, appliedOnly bool) (Intent, error) {
	query := "SELECT intent_json FROM cascade_intents ORDER BY rowid DESC"
	if appliedOnly {
		query = "SELECT intent_json FROM cascade_intents WHERE status='Applied' ORDER BY rowid DESC"
	}
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return Intent{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return Intent{}, err
		}
		var in Intent
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			return Intent{}, err
		}
		if in.Config.CascadeID == cascadeID {
			return in, nil
		}
	}
	if err := rows.Err(); err != nil {
		return Intent{}, err
	}
	return Intent{}, ErrUnknownOperation
}

func (s *SQLiteStore) LoadState(ctx context.Context, id string) (State, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT state_json FROM cascade_states WHERE cascade_id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return State{}, ErrUnknownOperation
	}
	if err != nil {
		return State{}, err
	}
	var st State
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return State{}, err
	}
	return st, nil
}

// Gate is implemented by runtime/Gate adapters for ApplyCascade/ObserveCascade.
type Gate interface {
	ApplyCascade(ctx context.Context, operationID string, cfg Config) error
	ObserveCascade(ctx context.Context, cascadeID string) (*Observation, error)
}

type AuditEvent struct {
	At        time.Time
	Operation string
	CascadeID string
	Action    string
	Outcome   string
	Detail    string
}

type Engine struct {
	Store Store
	Gate  Gate
	Now   func() time.Time
	Audit func(AuditEvent)
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Engine) audit(op, cascadeID, action, outcome, detail string) {
	if e.Audit != nil {
		e.Audit(AuditEvent{At: e.now(), Operation: op, CascadeID: cascadeID, Action: action, Outcome: outcome, Detail: detail})
	}
}

// ApplyCascade durably records intent before calling Gate, then confirms only
// through ObserveCascade. A lost reply or crash leaves Pending for Recover.
func (e *Engine) ApplyCascade(ctx context.Context, cfg Config) (Observation, error) {
	if e.Store == nil || e.Gate == nil || cfg.Validate() != nil {
		return Observation{}, ErrInvalid
	}
	digest := cfg.Digest()
	if existing, err := e.Store.GetIntent(ctx, cfg.OperationID); err == nil {
		if existing.Digest != digest {
			e.audit(cfg.OperationID, cfg.CascadeID, "apply", "Conflict", "operation ID reuse")
			return Observation{}, ErrOperationConflict
		}
		if existing.Status == "Applied" && existing.State != nil {
			return stateObservation(*existing.State), nil
		}
		return e.Recover(ctx, cfg.OperationID)
	} else if !errors.Is(err, ErrUnknownOperation) {
		return Observation{}, err
	}
	if prev, err := e.Store.LoadState(ctx, cfg.CascadeID); err == nil {
		if cfg.Version < prev.Version {
			return Observation{}, ErrStaleVersion
		}
		if cfg.Version == prev.Version && prev.ConfigDigest != digest {
			return Observation{}, ErrVersionConflict
		}
		if cfg.Version == prev.Version && prev.ConfigDigest == digest {
			return stateObservation(prev), nil
		}
	} else if !errors.Is(err, ErrUnknownOperation) {
		return Observation{}, err
	}
	intent := Intent{OperationID: cfg.OperationID, Digest: digest, Status: "Pending", Config: cfg}
	if err := e.Store.SaveIntent(ctx, intent); err != nil {
		return Observation{}, err
	}
	e.audit(cfg.OperationID, cfg.CascadeID, "apply", "Pending", "intent stored")
	if err := e.Gate.ApplyCascade(ctx, cfg.OperationID, cfg); err != nil {
		e.audit(cfg.OperationID, cfg.CascadeID, "apply", "Unknown", "gate mutation outcome unknown")
		return Observation{}, err
	}
	return e.confirm(ctx, intent)
}

func (e *Engine) confirm(ctx context.Context, intent Intent) (Observation, error) {
	obs, err := e.Gate.ObserveCascade(ctx, intent.Config.CascadeID)
	if err != nil || obs == nil {
		return Observation{}, ErrUnconfirmed
	}
	if obs.Version != intent.Config.Version || obs.PolicyVersion != intent.Config.PolicyVersion {
		return Observation{}, ErrUnconfirmed
	}
	if obs.Status != "active" && obs.Status != "unavailable" {
		return Observation{}, ErrUnconfirmed
	}
	if obs.Status == "active" {
		found := false
		for _, ex := range intent.Config.Exits {
			if ex.ID == obs.ActiveExit && ex.Enabled {
				found = true
			}
		}
		if !found {
			return Observation{}, ErrUnconfirmed
		}
	}
	if obs.Status == "unavailable" && obs.ActiveExit != "" {
		return Observation{}, ErrUnconfirmed
	}
	st := State{CascadeID: obs.CascadeID, Version: obs.Version, PolicyVersion: obs.PolicyVersion, Protocol: intent.Config.Protocol, ConfigDigest: intent.Digest, ActiveExit: obs.ActiveExit, Status: obs.Status, Exits: obs.Exits, LastSwitchAt: obs.LastSwitchAt, LastSwitchReason: obs.LastSwitchReason, OperationID: intent.OperationID, UpdatedAt: e.now()}
	if err := e.Store.SaveState(ctx, st); err != nil {
		return Observation{}, err
	}
	intent.Status = "Applied"
	intent.State = &st
	if err := e.Store.SaveIntent(ctx, intent); err != nil {
		return Observation{}, err
	}
	e.audit(intent.OperationID, intent.Config.CascadeID, "apply", "Applied", obs.Status)
	return stateObservation(st), nil
}

// Recover observes a pending operation without repeating the mutation.
func (e *Engine) Recover(ctx context.Context, operationID string) (Observation, error) {
	if e.Store == nil || e.Gate == nil || operationID == "" {
		return Observation{}, ErrInvalid
	}
	intent, err := e.Store.GetIntent(ctx, operationID)
	if err != nil {
		return Observation{}, err
	}
	if intent.Status == "Applied" && intent.State != nil {
		return stateObservation(*intent.State), nil
	}
	e.audit(operationID, intent.Config.CascadeID, "recover", "Pending", "observe only")
	return e.confirm(ctx, intent)
}

func stateObservation(st State) Observation {
	return Observation{CascadeID: st.CascadeID, Version: st.Version, PolicyVersion: st.PolicyVersion, ActiveExit: st.ActiveExit, Status: st.Status, Exits: st.Exits, LastSwitchAt: st.LastSwitchAt, LastSwitchReason: st.LastSwitchReason, OperationID: st.OperationID, ObservedAt: st.UpdatedAt}
}

// Observe reads the last confirmed state without mutating datapath.
func (e *Engine) Observe(ctx context.Context, cascadeID string) (State, error) {
	if e.Store == nil || cascadeID == "" {
		return State{}, ErrInvalid
	}
	return e.Store.LoadState(ctx, cascadeID)
}

// ApplyHealth evaluates local health results and persists the updated state.
func (e *Engine) ApplyHealth(ctx context.Context, cfg Config, results []HealthResult, now time.Time) (State, error) {
	if e.Store == nil || cfg.Validate() != nil {
		return State{}, ErrInvalid
	}
	prev, err := e.Store.LoadState(ctx, cfg.CascadeID)
	if err != nil && !errors.Is(err, ErrUnknownOperation) {
		return State{}, err
	}
	next, err := Evaluate(cfg, prev, results, now)
	if err != nil {
		return State{}, err
	}
	if next.Status == "unavailable" {
		e.audit(cfg.OperationID, cfg.CascadeID, "failover", "FailClosed", "no healthy exit")
	} else if next.ActiveExit != prev.ActiveExit {
		e.audit(cfg.OperationID, cfg.CascadeID, "failover", "Active", "exit="+next.ActiveExit+" reason="+next.LastSwitchReason)
	}
	if next.LastSwitchReason == "manual_force" {
		e.audit(cfg.OperationID, cfg.CascadeID, "manual_switch", "Forced", "exit="+next.ActiveExit)
	}
	if err := e.Store.SaveState(ctx, next); err != nil {
		return State{}, err
	}
	return next, nil
}

var _ = fmt.Sprintf
