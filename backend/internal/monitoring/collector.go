// Package monitoring implements the independent Probe and Collector backend
// for E07: observations with point/type/time/status, bounded probe queue,
// deduplication, retention, Stale/Unknown freshness, alerts and history gaps.
package monitoring

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrInvalid      = errors.New("invalid monitoring input")
	ErrUnauthorized = errors.New("monitoring unauthorized")
	ErrNotFound     = errors.New("monitoring record not found")
)

const (
	StatusUp       = "Up"
	StatusDown     = "Down"
	StatusDegraded = "Degraded"
	StatusUnknown  = "Unknown"
	StatusStale    = "Stale"
)

type Observation struct {
	ID         string    `json:"id"`
	ProbeID    string    `json:"probe_id"`
	Point      string    `json:"point"`
	CheckType  string    `json:"type"`
	Target     string    `json:"target,omitempty"`
	Status     string    `json:"status"`
	ObservedAt time.Time `json:"observed_at"`
	ReceivedAt time.Time `json:"received_at,omitempty"`
	LatencyMS  *int64    `json:"latency_ms,omitempty"`
	Detail     string    `json:"detail,omitempty"`
}

type Heartbeat struct {
	ProbeID    string    `json:"probe_id"`
	NodeID     string    `json:"node_id,omitempty"`
	SentAt     time.Time `json:"sent_at"`
	ReceivedAt time.Time `json:"received_at,omitempty"`
}

type Alert struct {
	ID        int64      `json:"id"`
	Key       string     `json:"key"`
	State     string     `json:"state"`
	Reason    string     `json:"reason"`
	OpenedAt  time.Time  `json:"opened_at"`
	ClosedAt  *time.Time `json:"closed_at,omitempty"`
	OpenedObs string     `json:"opened_observation"`
	ClosedObs string     `json:"closed_observation,omitempty"`
}

type ProbeStatus struct {
	ProbeID      string        `json:"probe_id"`
	NodeID       string        `json:"node_id,omitempty"`
	Point        string        `json:"point,omitempty"`
	Status       string        `json:"status"`
	Freshness    string        `json:"freshness"`
	LastSeen     *time.Time    `json:"last_seen,omitempty"`
	LastObserved *time.Time    `json:"last_observed,omitempty"`
	Checks       []CheckStatus `json:"checks"`
}

type CheckStatus struct {
	Point      string     `json:"point"`
	CheckType  string     `json:"type"`
	Target     string     `json:"target,omitempty"`
	Status     string     `json:"status"`
	Freshness  string     `json:"freshness"`
	LastKnown  string     `json:"last_known_status,omitempty"`
	ObservedAt *time.Time `json:"observed_at,omitempty"`
	LatencyMS  *int64     `json:"latency_ms,omitempty"`
	Detail     string     `json:"detail,omitempty"`
}

type ConnectivityCell struct {
	Point      string     `json:"point"`
	CheckType  string     `json:"type"`
	Target     string     `json:"target,omitempty"`
	Status     string     `json:"status"`
	Freshness  string     `json:"freshness"`
	LastKnown  string     `json:"last_known_status,omitempty"`
	ObservedAt *time.Time `json:"observed_at,omitempty"`
	Probes     []string   `json:"probes"`
}

type HistoryGap struct {
	From       time.Time `json:"from"`
	To         time.Time `json:"to"`
	DurationMS int64     `json:"duration_ms"`
	Reason     string    `json:"reason"`
}

type History struct {
	Observations []Observation `json:"observations"`
	Gaps         []HistoryGap  `json:"gaps"`
}

type Config struct {
	Retention      time.Duration
	StaleAfter     time.Duration
	GapAfter       time.Duration
	AlertThreshold int
	Now            func() time.Time
}

type Collector struct {
	db  *sql.DB
	cfg Config
	mu  sync.Mutex
}

func Open(path string, cfg Config) (*Collector, error) {
	if path == "" {
		return nil, ErrInvalid
	}
	if cfg.Retention <= 0 {
		cfg.Retention = 24 * time.Hour
	}
	if cfg.StaleAfter <= 0 {
		cfg.StaleAfter = 2 * time.Minute
	}
	if cfg.GapAfter <= 0 {
		cfg.GapAfter = 2 * cfg.StaleAfter
	}
	if cfg.AlertThreshold <= 0 {
		cfg.AlertThreshold = 3
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS observations (
		id TEXT PRIMARY KEY NOT NULL,
		probe_id TEXT NOT NULL,
		point TEXT NOT NULL,
		check_type TEXT NOT NULL,
		target TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL CHECK(status IN ('Up','Down','Degraded','Unknown')),
		observed_at INTEGER NOT NULL,
		received_at INTEGER NOT NULL,
		latency_ms INTEGER,
		detail TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS observations_lookup ON observations(probe_id, check_type, observed_at);
	CREATE TABLE IF NOT EXISTS probe_heartbeats (
		probe_id TEXT PRIMARY KEY NOT NULL,
		node_id TEXT NOT NULL DEFAULT '',
		point TEXT NOT NULL DEFAULT '',
		last_seen INTEGER NOT NULL,
		received_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS alerts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		rule_key TEXT NOT NULL,
		state TEXT NOT NULL CHECK(state IN ('open','closed')),
		reason TEXT NOT NULL,
		opened_at INTEGER NOT NULL,
		closed_at INTEGER,
		opened_obs TEXT NOT NULL,
		closed_obs TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS alerts_key ON alerts(rule_key, state);`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize monitoring schema: %w", err)
	}
	return &Collector{db: db, cfg: cfg}, nil
}

func (c *Collector) Close() error { return c.db.Close() }

func validObs(o Observation) bool {
	if o.ID == "" || len(o.ID) > 128 || o.ProbeID == "" || len(o.ProbeID) > 128 || o.Point == "" || len(o.Point) > 128 ||
		o.CheckType == "" || len(o.CheckType) > 64 || len(o.Target) > 512 || len(o.Detail) > 512 || o.ObservedAt.IsZero() {
		return false
	}
	switch o.Status {
	case StatusUp, StatusDown, StatusDegraded, StatusUnknown:
		return true
	}
	return false
}

// Ingest stores a batch idempotently. Duplicate observation IDs are ignored
// (first write wins). It returns the number of newly stored observations.
func (c *Collector) Ingest(ctx context.Context, batch []Observation) (int, error) {
	if len(batch) == 0 || len(batch) > 1000 {
		return 0, ErrInvalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.cfg.Now()
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stored := 0
	for _, o := range batch {
		if !validObs(o) {
			return 0, ErrInvalid
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO observations(id,probe_id,point,check_type,target,status,observed_at,received_at,latency_ms,detail)
			VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
			o.ID, o.ProbeID, o.Point, o.CheckType, o.Target, o.Status, o.ObservedAt.UnixNano(), now.UnixNano(), o.LatencyMS, o.Detail)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		if n > 0 {
			stored++
			if _, err := tx.ExecContext(ctx, `INSERT INTO probe_heartbeats(probe_id,node_id,point,last_seen,received_at)
				VALUES(?,?,?,?,?) ON CONFLICT(probe_id) DO UPDATE SET
				node_id=CASE WHEN excluded.node_id<>'' THEN excluded.node_id ELSE probe_heartbeats.node_id END,
				point=CASE WHEN excluded.point<>'' THEN excluded.point ELSE probe_heartbeats.point END,
				last_seen=MAX(probe_heartbeats.last_seen, excluded.last_seen),
				received_at=excluded.received_at`,
				o.ProbeID, "", o.Point, o.ObservedAt.UnixNano(), now.UnixNano()); err != nil {
				return 0, err
			}
			if err := c.evaluateAlertTx(ctx, tx, o); err != nil {
				return 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return stored, nil
}

func (c *Collector) Heartbeat(ctx context.Context, h Heartbeat) error {
	if h.ProbeID == "" || len(h.ProbeID) > 128 || h.SentAt.IsZero() || len(h.NodeID) > 128 {
		return ErrInvalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.cfg.Now()
	_, err := c.db.ExecContext(ctx, `INSERT INTO probe_heartbeats(probe_id,node_id,point,last_seen,received_at)
		VALUES(?,?,?,?,?) ON CONFLICT(probe_id) DO UPDATE SET
		node_id=CASE WHEN excluded.node_id<>'' THEN excluded.node_id ELSE probe_heartbeats.node_id END,
		last_seen=MAX(probe_heartbeats.last_seen, excluded.last_seen),
		received_at=excluded.received_at`, h.ProbeID, h.NodeID, "", h.SentAt.UnixNano(), now.UnixNano())
	return err
}

func ruleKey(o Observation) string {
	return o.ProbeID + "|" + o.Point + "|" + o.CheckType + "|" + o.Target
}

func (c *Collector) evaluateAlertTx(ctx context.Context, tx *sql.Tx, o Observation) error {
	key := ruleKey(o)
	var openID int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM alerts WHERE rule_key=? AND state='open' ORDER BY id DESC LIMIT 1", key).Scan(&openID)
	hasOpen := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	switch o.Status {
	case StatusDown:
		if hasOpen {
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT status FROM observations WHERE probe_id=? AND point=? AND check_type=? AND target=? ORDER BY observed_at DESC, received_at DESC LIMIT ?`, o.ProbeID, o.Point, o.CheckType, o.Target, c.cfg.AlertThreshold)
		if err != nil {
			return err
		}
		count := 0
		for rows.Next() {
			var st string
			if err := rows.Scan(&st); err != nil {
				rows.Close()
				return err
			}
			if st != StatusDown {
				break
			}
			count++
		}
		rows.Close()
		if count >= c.cfg.AlertThreshold {
			_, err = tx.ExecContext(ctx, `INSERT INTO alerts(rule_key,state,reason,opened_at,opened_obs) VALUES(?,?,?,?,?)`,
				key, "open", "down", o.ObservedAt.UnixNano(), o.ID)
			return err
		}
	case StatusUp:
		if hasOpen {
			_, err := tx.ExecContext(ctx, `UPDATE alerts SET state='closed',closed_at=?,closed_obs=? WHERE id=?`,
				o.ObservedAt.UnixNano(), o.ID, openID)
			return err
		}
	}
	return nil
}

func (c *Collector) Prune(ctx context.Context) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cutoff := c.cfg.Now().Add(-c.cfg.Retention).UnixNano()
	res, err := c.db.ExecContext(ctx, "DELETE FROM observations WHERE observed_at < ?", cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (c *Collector) Status(ctx context.Context, now time.Time) ([]ProbeStatus, error) {
	if now.IsZero() {
		now = c.cfg.Now()
	}
	rows, err := c.db.QueryContext(ctx, `SELECT p.probe_id,p.node_id,p.point,p.last_seen,
		(SELECT MAX(observed_at) FROM observations o WHERE o.probe_id=p.probe_id)
		FROM probe_heartbeats p ORDER BY p.probe_id`)
	if err != nil {
		return nil, err
	}
	type probeRow struct {
		ps       ProbeStatus
		lastSeen int64
		lastObs  sql.NullInt64
	}
	var raw []probeRow
	for rows.Next() {
		var r probeRow
		if err := rows.Scan(&r.ps.ProbeID, &r.ps.NodeID, &r.ps.Point, &r.lastSeen, &r.lastObs); err != nil {
			rows.Close()
			return nil, err
		}
		raw = append(raw, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	var out []ProbeStatus
	for _, r := range raw {
		ps := r.ps
		t := time.Unix(0, r.lastSeen).UTC()
		ps.LastSeen = &t
		if r.lastObs.Valid {
			lt := time.Unix(0, r.lastObs.Int64).UTC()
			ps.LastObserved = &lt
		}
		if ps.Point == "" {
			var point string
			_ = c.db.QueryRowContext(ctx, "SELECT point FROM observations WHERE probe_id=? ORDER BY observed_at DESC LIMIT 1", ps.ProbeID).Scan(&point)
			ps.Point = point
		}
		ps.Freshness = freshness(now, t, c.cfg.StaleAfter)
		checks, err := c.checksForProbe(ctx, ps.ProbeID, now)
		if err != nil {
			return nil, err
		}
		ps.Checks = checks
		ps.Status = aggregateStatus(checks, ps.Freshness)
		out = append(out, ps)
	}
	return out, nil
}

func aggregateStatus(checks []CheckStatus, probeFreshness string) string {
	if len(checks) == 0 {
		return StatusUnknown
	}
	down, up, stale := false, false, false
	for _, c := range checks {
		switch c.Status {
		case StatusDown:
			down = true
		case StatusUp:
			up = true
		case StatusStale:
			stale = true
		}
	}
	if down {
		return StatusDown
	}
	if up {
		return StatusUp
	}
	if stale {
		return StatusStale
	}
	if probeFreshness == StatusUnknown {
		return StatusUnknown
	}
	return StatusUnknown
}

func freshness(now, last time.Time, staleAfter time.Duration) string {
	if last.IsZero() {
		return StatusUnknown
	}
	if now.Sub(last) > staleAfter {
		return StatusStale
	}
	return "Fresh"
}

func (c *Collector) checksForProbe(ctx context.Context, probeID string, now time.Time) ([]CheckStatus, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT point,check_type,target,
		(SELECT status FROM observations x WHERE x.probe_id=o.probe_id AND x.point=o.point AND x.check_type=o.check_type AND x.target=o.target ORDER BY observed_at DESC, received_at DESC LIMIT 1),
		(SELECT observed_at FROM observations x WHERE x.probe_id=o.probe_id AND x.point=o.point AND x.check_type=o.check_type AND x.target=o.target ORDER BY observed_at DESC, received_at DESC LIMIT 1),
		(SELECT latency_ms FROM observations x WHERE x.probe_id=o.probe_id AND x.point=o.point AND x.check_type=o.check_type AND x.target=o.target ORDER BY observed_at DESC, received_at DESC LIMIT 1),
		(SELECT detail FROM observations x WHERE x.probe_id=o.probe_id AND x.point=o.point AND x.check_type=o.check_type AND x.target=o.target ORDER BY observed_at DESC, received_at DESC LIMIT 1)
		FROM observations o WHERE o.probe_id=? GROUP BY point,check_type,target ORDER BY point,check_type,target`, probeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CheckStatus
	for rows.Next() {
		var cs CheckStatus
		var lastKnown string
		var observed int64
		var latency sql.NullInt64
		var detail string
		if err := rows.Scan(&cs.Point, &cs.CheckType, &cs.Target, &lastKnown, &observed, &latency, &detail); err != nil {
			return nil, err
		}
		t := time.Unix(0, observed).UTC()
		cs.ObservedAt = &t
		cs.LastKnown = lastKnown
		cs.Detail = detail
		if latency.Valid {
			v := latency.Int64
			cs.LatencyMS = &v
		}
		if freshness(now, t, c.cfg.StaleAfter) == "Fresh" {
			cs.Status = lastKnown
			cs.Freshness = "Fresh"
		} else {
			cs.Status = StatusStale
			cs.Freshness = StatusStale
		}
		out = append(out, cs)
	}
	return out, rows.Err()
}

func (c *Collector) Connectivity(ctx context.Context, now time.Time) ([]ConnectivityCell, error) {
	if now.IsZero() {
		now = c.cfg.Now()
	}
	rows, err := c.db.QueryContext(ctx, `SELECT point,check_type,target,status,observed_at,probe_id
		FROM observations ORDER BY point,check_type,target,observed_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type key struct{ point, typ, target string }
	cells := map[key]*ConnectivityCell{}
	var order []key
	for rows.Next() {
		var point, typ, target, status, probe string
		var observed int64
		if err := rows.Scan(&point, &typ, &target, &status, &observed, &probe); err != nil {
			return nil, err
		}
		k := key{point, typ, target}
		cell, ok := cells[k]
		if !ok {
			cell = &ConnectivityCell{Point: point, CheckType: typ, Target: target, LastKnown: status}
			cells[k] = cell
			order = append(order, k)
		}
		// first row per key is the latest observation
		if cell.ObservedAt == nil {
			t := time.Unix(0, observed).UTC()
			cell.ObservedAt = &t
			if freshness(now, t, c.cfg.StaleAfter) == "Fresh" {
				cell.Status = status
				cell.Freshness = "Fresh"
			} else {
				cell.Status = StatusStale
				cell.Freshness = StatusStale
			}
		}
		if len(cell.Probes) == 0 || cell.Probes[len(cell.Probes)-1] != probe {
			// avoid duplicate probes while preserving order
			seen := false
			for _, p := range cell.Probes {
				if p == probe {
					seen = true
				}
			}
			if !seen {
				cell.Probes = append(cell.Probes, probe)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]ConnectivityCell, 0, len(order))
	for _, k := range order {
		out = append(out, *cells[k])
	}
	return out, nil
}

type HistoryQuery struct {
	ProbeID   string
	CheckType string
	From, To  time.Time
	Limit     int
}

func (c *Collector) History(ctx context.Context, q HistoryQuery) (History, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 500
	}
	if !q.From.IsZero() && !q.To.IsZero() && q.To.Before(q.From) {
		return History{}, ErrInvalid
	}
	args := []any{}
	where := []string{"1=1"}
	if q.ProbeID != "" {
		where = append(where, "probe_id=?")
		args = append(args, q.ProbeID)
	}
	if q.CheckType != "" {
		where = append(where, "check_type=?")
		args = append(args, q.CheckType)
	}
	if !q.From.IsZero() {
		where = append(where, "observed_at>=?")
		args = append(args, q.From.UnixNano())
	}
	if !q.To.IsZero() {
		where = append(where, "observed_at<=?")
		args = append(args, q.To.UnixNano())
	}
	args = append(args, q.Limit)
	rows, err := c.db.QueryContext(ctx, `SELECT id,probe_id,point,check_type,target,status,observed_at,received_at,latency_ms,detail
		FROM observations WHERE `+strings.Join(where, " AND ")+` ORDER BY observed_at, received_at LIMIT ?`, args...)
	if err != nil {
		return History{}, err
	}
	defer rows.Close()
	var obs []Observation
	for rows.Next() {
		var o Observation
		var observed, received int64
		var latency sql.NullInt64
		if err := rows.Scan(&o.ID, &o.ProbeID, &o.Point, &o.CheckType, &o.Target, &o.Status, &observed, &received, &latency, &o.Detail); err != nil {
			return History{}, err
		}
		o.ObservedAt = time.Unix(0, observed).UTC()
		o.ReceivedAt = time.Unix(0, received).UTC()
		if latency.Valid {
			v := latency.Int64
			o.LatencyMS = &v
		}
		obs = append(obs, o)
	}
	if err := rows.Err(); err != nil {
		return History{}, err
	}
	h := History{Observations: obs, Gaps: []HistoryGap{}}
	// Gaps are computed for the same probe/check sequence; a mixed query
	// still reports any explicit interval exceeding GapAfter.
	for i := 1; i < len(obs); i++ {
		if obs[i].ProbeID != obs[i-1].ProbeID || obs[i].CheckType != obs[i-1].CheckType {
			continue
		}
		delta := obs[i].ObservedAt.Sub(obs[i-1].ObservedAt)
		if delta > c.cfg.GapAfter {
			h.Gaps = append(h.Gaps, HistoryGap{From: obs[i-1].ObservedAt, To: obs[i].ObservedAt, DurationMS: delta.Milliseconds(), Reason: "no_observations"})
		}
	}
	return h, nil
}

func (c *Collector) Alerts(ctx context.Context, state string) ([]Alert, error) {
	if state != "" && state != "open" && state != "closed" {
		return nil, ErrInvalid
	}
	query := `SELECT id,rule_key,state,reason,opened_at,closed_at,opened_obs,closed_obs FROM alerts`
	args := []any{}
	if state != "" {
		query += " WHERE state=?"
		args = append(args, state)
	}
	query += " ORDER BY id"
	rows, err := c.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Alert
	for rows.Next() {
		var a Alert
		var opened int64
		var closed sql.NullInt64
		if err := rows.Scan(&a.ID, &a.Key, &a.State, &a.Reason, &opened, &closed, &a.OpenedObs, &a.ClosedObs); err != nil {
			return nil, err
		}
		a.OpenedAt = time.Unix(0, opened).UTC()
		if closed.Valid {
			t := time.Unix(0, closed.Int64).UTC()
			a.ClosedAt = &t
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Handler exposes the Collector API. Probe tokens may only post observations
// and heartbeats; the API token may read status/connectivity/history/alerts.
type Handler struct {
	Collector   *Collector
	ProbeTokens map[string]string
	APIToken    string
	Now         func() time.Time
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	if h.Collector != nil && h.Collector.cfg.Now != nil {
		return h.Collector.cfg.Now()
	}
	return time.Now()
}

func (h *Handler) bearer(r *http.Request) string {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return raw
}

func (h *Handler) probeAllowed(r *http.Request) (string, bool) {
	token := h.bearer(r)
	if token == "" {
		return "", false
	}
	for id, want := range h.ProbeTokens {
		if subtle.ConstantTimeCompare([]byte(token), []byte(want)) == 1 {
			return id, true
		}
	}
	return "", false
}

func (h *Handler) apiAllowed(r *http.Request) bool {
	token := h.bearer(r)
	return token != "" && h.APIToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(h.APIToken)) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Collector == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/healthz":
		w.WriteHeader(http.StatusNoContent)
		return
	case r.Method == http.MethodGet && r.URL.Path == "/readyz":
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if err := h.Collector.db.PingContext(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/monitoring/observations":
		probeID, ok := h.probeAllowed(r)
		if !ok {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
			return
		}
		var batch []Observation
		r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&batch); err != nil || dec.Decode(new(any)) != io.EOF {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
			return
		}
		for _, o := range batch {
			if o.ProbeID != probeID {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "probe identity mismatch"})
				return
			}
		}
		n, err := h.Collector.Ingest(r.Context(), batch)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid observation"})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]int{"accepted": len(batch), "stored": n, "duplicates": len(batch) - n})
		return
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/monitoring/heartbeat":
		probeID, ok := h.probeAllowed(r)
		if !ok {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
			return
		}
		var hb Heartbeat
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&hb); err != nil || hb.ProbeID != probeID || hb.SentAt.IsZero() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
			return
		}
		if err := h.Collector.Heartbeat(r.Context(), hb); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid heartbeat"})
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/monitoring/"):
		if !h.apiAllowed(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
			return
		}
		switch r.URL.Path {
		case "/api/v1/monitoring/status":
			status, err := h.Collector.Status(r.Context(), h.now())
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unavailable"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"probes": status})
		case "/api/v1/monitoring/connectivity":
			cells, err := h.Collector.Connectivity(r.Context(), h.now())
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unavailable"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"cells": cells})
		case "/api/v1/monitoring/history":
			q, err := parseHistoryQuery(r.URL.RawQuery)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
				return
			}
			hist, err := h.Collector.History(r.Context(), q)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
				return
			}
			writeJSON(w, http.StatusOK, hist)
		case "/api/v1/monitoring/alerts":
			state := r.URL.Query().Get("state")
			alerts, err := h.Collector.Alerts(r.Context(), state)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"alerts": alerts})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
		return
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func parseHistoryQuery(raw string) (HistoryQuery, error) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return HistoryQuery{}, ErrInvalid
	}
	q := HistoryQuery{}
	for key, list := range values {
		if len(list) != 1 || list[0] == "" {
			return HistoryQuery{}, ErrInvalid
		}
		switch key {
		case "probe_id":
			q.ProbeID = list[0]
		case "type":
			q.CheckType = list[0]
		case "from":
			t, err := time.Parse(time.RFC3339, list[0])
			if err != nil {
				return HistoryQuery{}, ErrInvalid
			}
			q.From = t
		case "to":
			t, err := time.Parse(time.RFC3339, list[0])
			if err != nil {
				return HistoryQuery{}, ErrInvalid
			}
			q.To = t
		case "limit":
			n, err := strconv.Atoi(list[0])
			if err != nil || n < 1 || n > 1000 {
				return HistoryQuery{}, ErrInvalid
			}
			q.Limit = n
		default:
			return HistoryQuery{}, ErrInvalid
		}
	}
	return q, nil
}
