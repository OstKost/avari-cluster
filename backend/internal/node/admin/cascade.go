package admin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	cascadepkg "github.com/OstKost/avari-cluster/backend/internal/cascade"
)

type CascadeGate interface {
	ApplyCascade(context.Context, cascadepkg.Config) error
	ObserveCascade(context.Context, string) (*cascadepkg.Observation, error)
}

type CascadeExitInput struct {
	ID       string `json:"id"`
	Priority int    `json:"priority"`
	Enabled  *bool  `json:"enabled,omitempty"`
}

type CascadeInput struct {
	Name     string             `json:"name,omitempty"`
	EntryID  string             `json:"entry_id,omitempty"`
	ExitID   string             `json:"exit_id,omitempty"`
	Protocol string             `json:"protocol,omitempty"`
	Mode     string             `json:"mode,omitempty"`
	Policy   json.RawMessage    `json:"policy,omitempty"`
	Exits    []CascadeExitInput `json:"exits,omitempty"`
	Force    bool               `json:"force,omitempty"`
}

type CascadeExitView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Priority int    `json:"priority"`
	Enabled  bool   `json:"enabled"`
	Status   string `json:"status"`
}

type CascadeRecord struct {
	ID            string             `json:"id"`
	Name          string             `json:"name"`
	EntryID       string             `json:"entry_id"`
	ExitID        string             `json:"exit_id"`
	Protocol      string             `json:"protocol"`
	Mode          string             `json:"mode"`
	Status        string             `json:"status"`
	ProfilesCount int                `json:"profiles_count"`
	LastSwitchAt  string             `json:"last_switch_at,omitempty"`
	Exits         []CascadeExitView  `json:"exits"`
	Version       uint64             `json:"version"`
	PolicyVersion uint64             `json:"policy_version"`
	Policy        *cascadepkg.Policy `json:"policy,omitempty"`
}

type storedCascade struct {
	ID            string
	Name          string
	EntryID       string
	ExitID        string
	Protocol      string
	Mode          string
	Status        string
	Policy        cascadepkg.Policy
	Exits         []cascadepkg.Exit
	Version       uint64
	PolicyVersion uint64
	LastSwitchAt  string
	UpdatedAt     string
}

func DecodeCascadePayload(raw []byte) (CascadeInput, error) {
	var in CascadeInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) == nil {
		return in, ErrInvalid
	}
	return in, nil
}

func runtimeProtocol(in string) (string, string, bool) {
	switch strings.ToLower(strings.TrimSpace(in)) {
	case "amneziawg", "awg":
		return "awg", "AmneziaWG", true
	case "hysteria 2", "hysteria2", "hy2":
		return "hy2", "Hysteria 2", true
	case "mieru":
		return "mieru", "Mieru", true
	}
	return "", "", false
}

func displayProtocol(rt string) string {
	switch rt {
	case "awg":
		return "AmneziaWG"
	case "hy2":
		return "Hysteria 2"
	case "mieru":
		return "Mieru"
	}
	return rt
}

func decodePolicy(raw json.RawMessage) (cascadepkg.Policy, error) {
	var p cascadepkg.Policy
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) == nil {
		return p, ErrInvalid
	}
	if err := p.Validate(); err != nil {
		return p, ErrInvalid
	}
	return p, nil
}

func policyEqual(a, b cascadepkg.Policy) bool {
	ra, _ := json.Marshal(a)
	rb, _ := json.Marshal(b)
	return bytes.Equal(ra, rb)
}

func normalizeExits(inputs []CascadeExitInput) ([]cascadepkg.Exit, error) {
	if len(inputs) == 0 || len(inputs) > 64 {
		return nil, ErrInvalid
	}
	seen := map[string]bool{}
	enabled := 0
	out := make([]cascadepkg.Exit, 0, len(inputs))
	for _, in := range inputs {
		if !ValidID(in.ID) || seen[in.ID] || in.Priority < 1 || in.Priority > 1000 {
			return nil, ErrInvalid
		}
		seen[in.ID] = true
		e := in.Enabled == nil || *in.Enabled
		if e {
			enabled++
		}
		out = append(out, cascadepkg.Exit{ID: in.ID, Priority: in.Priority, Enabled: e})
	}
	if enabled == 0 {
		return nil, ErrInvalid
	}
	return out, nil
}

func (s *Store) loadCascade(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (storedCascade, bool, error) {
	var c storedCascade
	var policyRaw, exitsRaw string
	err := q.QueryRowContext(ctx, `SELECT cascade_id,name,entry_id,exit_id,protocol,mode,status,policy_json,exits_json,version,policy_version,last_switch_at,updated_at FROM cascades WHERE cascade_id=?`, id).
		Scan(&c.ID, &c.Name, &c.EntryID, &c.ExitID, &c.Protocol, &c.Mode, &c.Status, &policyRaw, &exitsRaw, &c.Version, &c.PolicyVersion, &c.LastSwitchAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if json.Unmarshal([]byte(policyRaw), &c.Policy) != nil || json.Unmarshal([]byte(exitsRaw), &c.Exits) != nil {
		return c, false, ErrInvalid
	}
	return c, true, nil
}

func validateCascadeName(name string) bool {
	if name == "" || len(name) > 128 || strings.TrimSpace(name) != name || strings.ContainsAny(name, "\x00\r\n\t") {
		return false
	}
	return true
}

func buildCascadeConfig(op Operation, id string, nextVersion uint64, protocolRT string, policy cascadepkg.Policy, policyVersion uint64, exits []cascadepkg.Exit, manualExit string, force bool) cascadepkg.Config {
	policyCopy := cascadepkg.Policy{Version: policy.Version, Rules: append([]cascadepkg.Rule(nil), policy.Rules...)}
	return cascadepkg.Config{
		OperationID: op.OperationID, CascadeID: id, Version: nextVersion, PolicyVersion: policyVersion,
		Protocol: protocolRT, Exits: append([]cascadepkg.Exit(nil), exits...), Health: cascadepkg.DefaultHealthConfig(),
		ManualExit: manualExit, Force: force, Policy: &policyCopy,
	}
}

func (s *Store) HandleCascadeWrite(ctx context.Context, op Operation, in CascadeInput) error {
	if op.Status == StatusApplied {
		return nil
	}
	if !ValidID(op.TargetID) {
		return ErrInvalid
	}
	if s.cascade == nil {
		return ErrUnavailable
	}
	existing, exists, err := s.loadCascade(ctx, s.db, op.TargetID)
	if err != nil {
		return err
	}
	switchOnly := exists && in.Name == "" && in.EntryID == "" && in.Protocol == "" && in.Mode == "" && len(in.Policy) == 0 && len(in.Exits) == 0
	if switchOnly {
		if !ValidID(in.ExitID) || in.Force && exists == false {
			return ErrInvalid
		}
	} else {
		if in.Force {
			return ErrInvalid
		}
		if !exists {
			if in.Name == "" || in.EntryID == "" || in.ExitID == "" || in.Protocol == "" {
				return ErrInvalid
			}
			if in.Mode == "" {
				in.Mode = "Double Hop"
			}
		}
	}
	if in.Mode != "" && in.Mode != "Double Hop" {
		return ErrInvalid
	}
	if in.Mode != "" && exists && !switchOnly && in.Mode != "Double Hop" {
		return ErrInvalid
	}
	expected := uint64(0)
	if exists {
		expected = existing.Version
	}
	if op.ExpectedVersion != expected {
		return ErrConflict
	}
	nextVersion := uint64(1)
	if exists {
		nextVersion = existing.Version + 1
	}
	if nextVersion == ^uint64(0) {
		return ErrConflict
	}
	// Serialize mutations per cascade: a pending intent blocks another version.
	var pending string
	err = s.db.QueryRowContext(ctx, "SELECT operation_id FROM cascade_ops WHERE cascade_id=? AND status='Pending' AND operation_id<>? LIMIT 1", op.TargetID, op.OperationID).Scan(&pending)
	if err == nil {
		return ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	name, entryID, exitID, protocolDisplay := in.Name, in.EntryID, in.ExitID, in.Protocol
	protocolRT := ""
	var policy cascadepkg.Policy
	policyVersion := uint64(1)
	var exits []cascadepkg.Exit
	if exists {
		name, entryID, exitID, protocolDisplay = existing.Name, existing.EntryID, existing.ExitID, existing.Protocol
		policy, policyVersion = existing.Policy, existing.PolicyVersion
		exits = append([]cascadepkg.Exit(nil), existing.Exits...)
	}
	if !switchOnly {
		if exists {
			if in.Name != "" {
				name = in.Name
			}
			if in.EntryID != "" {
				entryID = in.EntryID
			}
			if in.ExitID != "" {
				exitID = in.ExitID
			}
			if in.Protocol != "" {
				protocolDisplay = in.Protocol
			}
		}
		if !validateCascadeName(name) || !ValidID(entryID) || !ValidID(exitID) || entryID == exitID {
			return ErrInvalid
		}
		rt, display, ok := runtimeProtocol(protocolDisplay)
		if !ok {
			return ErrInvalid
		}
		protocolRT, protocolDisplay = rt, display
		if len(in.Policy) > 0 && string(in.Policy) != "null" {
			nextPolicy, err := decodePolicy(in.Policy)
			if err != nil {
				return err
			}
			if exists && !policyEqual(nextPolicy, policy) {
				if nextPolicy.Version <= existing.PolicyVersion {
					return ErrConflict
				}
			}
			policy, policyVersion = nextPolicy, nextPolicy.Version
		} else if !exists {
			policy = cascadepkg.Policy{Version: 1, Rules: []cascadepkg.Rule{}}
			if policy.Validate() != nil {
				return ErrInvalid
			}
			policyVersion = 1
		}
		if len(in.Exits) > 0 {
			parsed, err := normalizeExits(in.Exits)
			if err != nil {
				return err
			}
			exits = parsed
		} else if !exists {
			exits = []cascadepkg.Exit{{ID: exitID, Priority: 1, Enabled: true}}
		}
	} else {
		if in.ExitID != "" {
			exitID = in.ExitID
		}
		rt, display, ok := runtimeProtocol(existing.Protocol)
		if !ok {
			return ErrInvalid
		}
		protocolRT, protocolDisplay = rt, display
	}
	_ = protocolDisplay
	targetEnabled := false
	for _, e := range exits {
		if e.ID == exitID && e.Enabled {
			targetEnabled = true
		}
	}
	if !targetEnabled {
		return ErrInvalid
	}
	if protocolRT == "" {
		rt, _, ok := runtimeProtocol(protocolDisplay)
		if !ok {
			return ErrInvalid
		}
		protocolRT = rt
	}
	manualExit := ""
	if switchOnly || exists && exitID != existing.ExitID {
		manualExit = exitID
	}
	cfg := buildCascadeConfig(op, op.TargetID, nextVersion, protocolRT, policy, policyVersion, exits, manualExit, in.Force)
	if cfg.Validate() != nil {
		return ErrInvalid
	}
	next := storedCascade{ID: op.TargetID, Name: name, EntryID: entryID, ExitID: exitID, Protocol: displayProtocol(protocolRT), Mode: "Double Hop", Status: "Pending", Policy: policy, Exits: exits, Version: nextVersion, PolicyVersion: policyVersion}
	if exists {
		next.Status = existing.Status
		next.LastSwitchAt = existing.LastSwitchAt
	}
	configRaw, _ := json.Marshal(cfg)
	digest := cfg.Digest()
	nextRaw, _ := json.Marshal(next)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now()
	if _, err := tx.ExecContext(ctx, `INSERT INTO cascade_ops(operation_id,cascade_id,config_json,digest,status,observation_json,error,updated_at)
		VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(operation_id) DO UPDATE SET cascade_id=excluded.cascade_id,config_json=excluded.config_json,digest=excluded.digest,status=excluded.status,updated_at=excluded.updated_at`,
		op.OperationID, op.TargetID, string(configRaw), digest, "Pending", "{}", "", now.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE admin_operations SET status=?,result_json=?,updated_at=? WHERE operation_id=?", StatusApplying, fmt.Sprintf(`{"cascade":%s}`, string(nextRaw)), now.UTC().Format(time.RFC3339Nano), op.OperationID); err != nil {
		return err
	}
	if err := recordAuditTx(ctx, tx, now, op.OperationID, op.ActorID, op.Action, op.TargetID, StatusApplying, "cascade intent stored"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := s.cascade.ApplyCascade(ctx, cfg); err != nil {
		if errors.Is(err, cascadepkg.ErrUnhealthyExit) || errors.Is(err, cascadepkg.ErrInvalid) ||
			errors.Is(err, cascadepkg.ErrOperationConflict) || errors.Is(err, cascadepkg.ErrVersionConflict) || errors.Is(err, cascadepkg.ErrStaleVersion) {
			_, _ = s.db.ExecContext(ctx, "UPDATE cascade_ops SET status=?,error=?,updated_at=? WHERE operation_id=?", StatusConflict, err.Error(), s.timestamp(), op.OperationID)
			_ = s.FailOperation(ctx, op.OperationID, StatusConflict, "cascade rejected: "+err.Error())
			return ErrConflict
		}
		_, _ = s.db.ExecContext(ctx, "UPDATE cascade_ops SET error=?,updated_at=? WHERE operation_id=?", err.Error(), s.timestamp(), op.OperationID)
		return nil
	}
	obs, err := s.cascade.ObserveCascade(ctx, op.TargetID)
	if err != nil || obs == nil {
		if err != nil {
			_, _ = s.db.ExecContext(ctx, "UPDATE cascade_ops SET error=?,updated_at=? WHERE operation_id=?", err.Error(), s.timestamp(), op.OperationID)
		}
		return nil
	}
	if err := s.confirmCascade(ctx, op.OperationID, cfg, obs); err != nil {
		_, _ = s.db.ExecContext(ctx, "UPDATE cascade_ops SET error=?,updated_at=? WHERE operation_id=?", err.Error(), s.timestamp(), op.OperationID)
		return nil
	}
	return nil
}

func observationMatches(cfg cascadepkg.Config, obs *cascadepkg.Observation) bool {
	if obs == nil || obs.CascadeID != cfg.CascadeID || obs.Version != cfg.Version || obs.PolicyVersion != cfg.PolicyVersion {
		return false
	}
	if obs.Status != "active" && obs.Status != "unavailable" {
		return false
	}
	if obs.Status == "unavailable" {
		return obs.ActiveExit == "" && cfg.ManualExit == ""
	}
	found := false
	for _, e := range cfg.Exits {
		if e.ID == obs.ActiveExit && e.Enabled {
			found = true
		}
	}
	if !found {
		return false
	}
	if cfg.ManualExit != "" && obs.ActiveExit != cfg.ManualExit {
		return false
	}
	return true
}

func (s *Store) confirmCascade(ctx context.Context, opID string, cfg cascadepkg.Config, obs *cascadepkg.Observation) error {
	if !observationMatches(cfg, obs) {
		return cascadepkg.ErrUnconfirmed
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	op, err := getOperationTx(ctx, tx, opID)
	if err != nil {
		return err
	}
	if op.Status == StatusApplied {
		return nil
	}
	var configRaw, digest, status string
	if err := tx.QueryRowContext(ctx, "SELECT config_json,digest,status FROM cascade_ops WHERE operation_id=?", opID).Scan(&configRaw, &digest, &status); err != nil {
		return err
	}
	if status != "Pending" {
		return cascadepkg.ErrUnconfirmed
	}
	// Reconstruct record from stored result or previous record.
	next, exists, err := s.loadCascade(ctx, tx, cfg.CascadeID)
	if err != nil {
		return err
	}
	var resultCascade struct {
		Cascade storedCascade `json:"cascade"`
		Error   string        `json:"error"`
	}
	_ = json.Unmarshal(op.Result, &resultCascade)
	storedNext := resultCascade.Cascade
	if storedNext.ID == "" {
		// Fall back to a minimal record for recovery.
		storedNext = storedCascade{ID: cfg.CascadeID, Name: cfg.CascadeID, EntryID: cfg.CascadeID, ExitID: obs.ActiveExit, Protocol: displayProtocol(cfg.Protocol), Mode: "Double Hop", Policy: cascadepkg.Policy{Version: cfg.PolicyVersion}, Exits: cfg.Exits, Version: cfg.Version, PolicyVersion: cfg.PolicyVersion}
	}
	if exists && storedNext.Version < next.Version {
		return ErrConflict
	}
	_ = next
	obsRaw, _ := json.Marshal(obs)
	now := s.now()
	statusLabel := "Active"
	if obs.Status == "unavailable" {
		statusLabel = "Unavailable"
	}
	exitID := obs.ActiveExit
	if exitID == "" {
		exitID = storedNext.ExitID
	}
	lastSwitch := storedNext.LastSwitchAt
	if obs.LastSwitchAt != nil {
		lastSwitch = obs.LastSwitchAt.UTC().Format(time.RFC3339)
	} else if lastSwitch == "" && (cfg.ManualExit != "" || cfg.Version > 0) {
		lastSwitch = now.UTC().Format(time.RFC3339)
	}
	policyRaw, _ := json.Marshal(storedNext.Policy)
	exitsRaw, _ := json.Marshal(storedNext.Exits)
	if _, err := tx.ExecContext(ctx, `INSERT INTO cascades(cascade_id,name,entry_id,exit_id,protocol,mode,status,policy_json,exits_json,version,policy_version,last_switch_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(cascade_id) DO UPDATE SET name=excluded.name,entry_id=excluded.entry_id,exit_id=excluded.exit_id,protocol=excluded.protocol,mode=excluded.mode,status=excluded.status,policy_json=excluded.policy_json,exits_json=excluded.exits_json,version=excluded.version,policy_version=excluded.policy_version,last_switch_at=excluded.last_switch_at,updated_at=excluded.updated_at`,
		cfg.CascadeID, storedNext.Name, storedNext.EntryID, exitID, displayProtocol(cfg.Protocol), "Double Hop", statusLabel,
		string(policyRaw), string(exitsRaw), cfg.Version, cfg.PolicyVersion, lastSwitch, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE cascade_ops SET status='Applied',observation_json=?,error='',updated_at=? WHERE operation_id=?", string(obsRaw), now.UTC().Format(time.RFC3339Nano), opID); err != nil {
		return err
	}
	if err := completeTx(ctx, tx, now, op, cfg.CascadeID, "cascade applied and observed", map[string]any{
		"cascade_id": cfg.CascadeID, "version": cfg.Version, "active_exit": obs.ActiveExit, "status": obs.Status,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// ReconcileCascades observes pending cascade intents without repeating the
// mutation and confirms only matching runtime observations.
func (s *Store) ReconcileCascades(ctx context.Context) error {
	if s.cascade == nil {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT operation_id,cascade_id,config_json FROM cascade_ops WHERE status='Pending' ORDER BY updated_at LIMIT 100")
	if err != nil {
		return err
	}
	type pending struct{ opID, cascadeID, config string }
	var list []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.opID, &p.cascadeID, &p.config); err != nil {
			rows.Close()
			return err
		}
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range list {
		var cfg cascadepkg.Config
		if json.Unmarshal([]byte(p.config), &cfg) != nil {
			continue
		}
		obs, err := s.cascade.ObserveCascade(ctx, p.cascadeID)
		if err != nil || obs == nil {
			continue
		}
		if observationMatches(cfg, obs) {
			_ = s.confirmCascade(ctx, p.opID, cfg, obs)
		}
	}
	return nil
}

func (s *Store) SetCascadeGate(g CascadeGate) { s.cascade = g }

func (s *Store) ListCascades(ctx context.Context) ([]CascadeRecord, error) {
	list, _, err := s.listCascades(ctx, true)
	return list, err
}

// ListCascadesLive reads the current runtime observation with a bounded
// timeout. When the runtime is unavailable it falls back to the last stored
// observation and reports stale=true so callers can surface the condition.
func (s *Store) ListCascadesLive(ctx context.Context) ([]CascadeRecord, bool, error) {
	list, stale, err := s.listCascades(ctx, true)
	return list, stale, err
}

func (s *Store) listCascades(ctx context.Context, live bool) ([]CascadeRecord, bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT cascade_id,name,entry_id,exit_id,protocol,mode,status,policy_json,exits_json,version,policy_version,last_switch_at,updated_at FROM cascades ORDER BY cascade_id`)
	if err != nil {
		return nil, false, err
	}
	type rawCascade struct {
		id, name, entry, exit, protocol, mode, status, policyRaw, exitsRaw, last, updated string
		version, policyVersion                                                            uint64
	}
	var rawList []rawCascade
	for rows.Next() {
		var r rawCascade
		if err := rows.Scan(&r.id, &r.name, &r.entry, &r.exit, &r.protocol, &r.mode, &r.status, &r.policyRaw, &r.exitsRaw, &r.version, &r.policyVersion, &r.last, &r.updated); err != nil {
			rows.Close()
			return nil, false, err
		}
		rawList = append(rawList, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, false, err
	}
	rows.Close()
	out := []CascadeRecord{}
	stale := false
	var liveCtx context.Context
	var cancel context.CancelFunc
	if live && s.cascade != nil {
		liveCtx, cancel = context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
	}
	for _, r := range rawList {
		var policy cascadepkg.Policy
		var exits []cascadepkg.Exit
		if json.Unmarshal([]byte(r.policyRaw), &policy) != nil || json.Unmarshal([]byte(r.exitsRaw), &exits) != nil {
			return nil, false, ErrInvalid
		}
		var obs *cascadepkg.Observation
		if live && s.cascade != nil {
			fresh, err := s.cascade.ObserveCascade(liveCtx, r.id)
			if err != nil || fresh == nil {
				stale = true
				obs = s.latestObservation(ctx, r.id)
			} else {
				obs = fresh
			}
		} else {
			obs = s.latestObservation(ctx, r.id)
		}
		status := r.status
		exitID := r.exit
		lastSwitch := r.last
		if obs != nil {
			switch obs.Status {
			case "active":
				status = "Active"
				if obs.ActiveExit != "" {
					exitID = obs.ActiveExit
				}
			case "unavailable":
				status = "Unavailable"
			}
			if obs.LastSwitchAt != nil {
				lastSwitch = obs.LastSwitchAt.UTC().Format(time.RFC3339)
			}
		}
		views := make([]CascadeExitView, 0, len(exits))
		health := map[string]cascadepkg.ExitState{}
		if obs != nil {
			for _, es := range obs.Exits {
				health[es.ID] = es
			}
		}
		for _, e := range exits {
			st := "Reserve"
			if obs == nil {
				if e.ID == exitID {
					st = "Active"
				}
			} else if obs.Status == "active" && obs.ActiveExit != "" {
				if e.ID == obs.ActiveExit {
					st = "Active"
				}
			} else if e.ID == exitID && obs.Status != "unavailable" {
				st = "Active"
			}
			if !e.Enabled {
				st = "Unavailable"
			} else if hs, ok := health[e.ID]; ok && !hs.Healthy && (obs == nil || e.ID != obs.ActiveExit) {
				st = "Unavailable"
			}
			if obs != nil && obs.Status == "unavailable" && e.ID == exitID {
				st = "Unavailable"
			}
			views = append(views, CascadeExitView{ID: e.ID, Name: e.ID, Priority: e.Priority, Enabled: e.Enabled, Status: st})
		}
		out = append(out, CascadeRecord{ID: r.id, Name: r.name, EntryID: r.entry, ExitID: exitID, Protocol: r.protocol, Mode: r.mode, Status: status, LastSwitchAt: lastSwitch, Exits: views, Version: r.version, PolicyVersion: r.policyVersion, Policy: &policy})
	}
	return out, stale, nil
}

func (s *Store) latestObservation(ctx context.Context, cascadeID string) *cascadepkg.Observation {
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT observation_json FROM cascade_ops WHERE cascade_id=? AND status='Applied' ORDER BY updated_at DESC LIMIT 1", cascadeID).Scan(&raw)
	if err != nil || raw == "" || raw == "{}" {
		return nil
	}
	var obs cascadepkg.Observation
	if json.Unmarshal([]byte(raw), &obs) != nil {
		return nil
	}
	return &obs
}
