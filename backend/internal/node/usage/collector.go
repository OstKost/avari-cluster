package usage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

var ErrOutboxConflict = errors.New("usage outbox sample conflict")

type Reading struct {
	NodeID               string
	ServerID             string
	AccountID            string
	ProfileID            string
	CredentialID         string
	CredentialGeneration int64
	CounterEpoch         int64
	Seq                  int64
	IntervalStart        string
	IntervalEnd          string
	RxBytes              int64
	TxBytes              int64
	ReceivedAt           string
}

// CounterAdapter is the read-only protocol counter source contract. Runtime
// adapters implement it for AWG/Hysteria2/Mieru/VLESS+REALITY in later tasks.
type CounterAdapter interface {
	Protocol() Protocol
	ReadCounters(ctx context.Context, now time.Time) ([]Reading, error)
}

type Gap struct {
	GapID                int64  `json:"gap_id"`
	NodeID               string `json:"node_id"`
	ProfileID            string `json:"profile_id"`
	CredentialID         string `json:"credential_id"`
	CredentialGeneration int64  `json:"credential_generation"`
	CounterEpoch         int64  `json:"counter_epoch"`
	SeqFrom              int64  `json:"seq_from"`
	SeqTo                int64  `json:"seq_to"`
	IntervalStart        string `json:"interval_start"`
	IntervalEnd          string `json:"interval_end"`
	Reason               string `json:"reason"`
	CreatedAt            string `json:"created_at"`
}

const bufferSchema = `
CREATE TABLE IF NOT EXISTS usage_outbox (
  sample_id TEXT PRIMARY KEY NOT NULL,
  payload_json TEXT NOT NULL,
  created_at TEXT NOT NULL,
  delivered_at TEXT,
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  last_error TEXT
);
CREATE TABLE IF NOT EXISTS usage_counter_state (
  node_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  credential_id TEXT NOT NULL,
  protocol TEXT NOT NULL,
  credential_generation INTEGER NOT NULL,
  counter_epoch INTEGER NOT NULL,
  last_seq INTEGER NOT NULL,
  last_rx INTEGER NOT NULL,
  last_tx INTEGER NOT NULL,
  last_interval_end TEXT NOT NULL,
  PRIMARY KEY (node_id, profile_id, credential_id, protocol)
);
CREATE TABLE IF NOT EXISTS usage_local_gaps (
  gap_id INTEGER PRIMARY KEY AUTOINCREMENT,
  node_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  credential_id TEXT NOT NULL,
  credential_generation INTEGER NOT NULL,
  counter_epoch INTEGER NOT NULL,
  seq_from INTEGER NOT NULL,
  seq_to INTEGER NOT NULL,
  interval_start TEXT NOT NULL,
  interval_end TEXT NOT NULL,
  reason TEXT NOT NULL,
  created_at TEXT NOT NULL
);
`

type Buffer struct{ db *sql.DB }

func OpenBuffer(ctx context.Context, db *sql.DB) (*Buffer, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	if _, err := db.ExecContext(ctx, bufferSchema); err != nil {
		return nil, fmt.Errorf("usage buffer schema: %w", err)
	}
	return &Buffer{db: db}, nil
}

// Enqueue persists a sample in the durable outbox idempotently by sample_id.
func (b *Buffer) Enqueue(ctx context.Context, sample Sample) (bool, error) {
	if !validSample(sample) {
		return false, ErrInvalid
	}
	raw, err := json.Marshal(sample)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	result, err := b.db.ExecContext(ctx, `INSERT INTO usage_outbox(sample_id,payload_json,created_at)
 VALUES(?,?,?) ON CONFLICT(sample_id) DO NOTHING`, sample.SampleID, string(raw), now)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 1 {
		return true, nil
	}
	var existing string
	if err := b.db.QueryRowContext(ctx, `SELECT payload_json FROM usage_outbox WHERE sample_id=?`, sample.SampleID).Scan(&existing); err != nil {
		return false, err
	}
	var decoded Sample
	if err := json.Unmarshal([]byte(existing), &decoded); err != nil {
		return false, err
	}
	if decoded != sample {
		return false, ErrOutboxConflict
	}
	return false, nil
}

// Pending returns undelivered samples in deterministic order.
func (b *Buffer) Pending(ctx context.Context, limit int) ([]Sample, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := b.db.QueryContext(ctx, `SELECT payload_json FROM usage_outbox WHERE delivered_at IS NULL ORDER BY created_at,sample_id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Sample, 0)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var sample Sample
		if err := json.Unmarshal([]byte(raw), &sample); err != nil {
			return nil, err
		}
		out = append(out, sample)
	}
	return out, rows.Err()
}

func (b *Buffer) MarkDelivered(ctx context.Context, sampleIDs []string) error {
	if len(sampleIDs) == 0 {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, id := range sampleIDs {
		if !validString(id) {
			return ErrInvalid
		}
		if _, err := b.db.ExecContext(ctx, `UPDATE usage_outbox SET delivered_at=? WHERE sample_id=?`, now, id); err != nil {
			return err
		}
	}
	return nil
}

func (b *Buffer) RecordAttempt(ctx context.Context, sampleID, errMsg string) error {
	if !validString(sampleID) {
		return ErrInvalid
	}
	_, err := b.db.ExecContext(ctx, `UPDATE usage_outbox SET attempts=attempts+1,last_error=? WHERE sample_id=?`, errMsg, sampleID)
	return err
}

func (b *Buffer) OpenGaps(ctx context.Context, limit int) ([]Gap, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := b.db.QueryContext(ctx, `SELECT gap_id,node_id,profile_id,credential_id,credential_generation,counter_epoch,seq_from,seq_to,interval_start,interval_end,reason,created_at
 FROM usage_local_gaps ORDER BY gap_id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Gap, 0)
	for rows.Next() {
		var g Gap
		if err := rows.Scan(&g.GapID, &g.NodeID, &g.ProfileID, &g.CredentialID, &g.CredentialGeneration,
			&g.CounterEpoch, &g.SeqFrom, &g.SeqTo, &g.IntervalStart, &g.IntervalEnd, &g.Reason, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (b *Buffer) PendingCount(ctx context.Context) (int64, error) {
	var n int64
	err := b.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_outbox WHERE delivered_at IS NULL`).Scan(&n)
	return n, err
}

type CollectResult struct {
	Enqueued int   `json:"enqueued"`
	Skipped  int   `json:"skipped"`
	Gaps     []Gap `json:"gaps"`
}

type Collector struct {
	nodeID   string
	buffer   *Buffer
	adapters []CounterAdapter
}

func NewCollector(nodeID string, buffer *Buffer, adapters ...CounterAdapter) (*Collector, error) {
	if !validString(nodeID) || buffer == nil {
		return nil, ErrInvalid
	}
	return &Collector{nodeID: nodeID, buffer: buffer, adapters: adapters}, nil
}

func (c *Collector) CollectOnce(ctx context.Context, now time.Time) (CollectResult, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var result CollectResult
	for _, adapter := range c.adapters {
		if adapter == nil || !validProtocol(adapter.Protocol()) {
			return result, ErrInvalid
		}
		readings, err := adapter.ReadCounters(ctx, now)
		if err != nil {
			return result, err
		}
		for _, reading := range readings {
			if reading.NodeID == "" {
				reading.NodeID = c.nodeID
			}
			outcome, gap, err := c.processReading(ctx, adapter.Protocol(), reading, now)
			if err != nil {
				return result, err
			}
			switch outcome {
			case "enqueued":
				result.Enqueued++
			case "skipped":
				result.Skipped++
			}
			if gap != nil {
				result.Gaps = append(result.Gaps, *gap)
			}
		}
	}
	return result, nil
}

func (c *Collector) processReading(ctx context.Context, protocol Protocol, r Reading, now time.Time) (string, *Gap, error) {
	if r.NodeID != c.nodeID || r.ServerID == "" || r.AccountID == "" || r.ProfileID == "" || r.CredentialID == "" ||
		r.CredentialGeneration < 0 || r.CounterEpoch < 0 || r.Seq < 0 || r.IntervalStart == "" || r.IntervalEnd == "" ||
		r.IntervalStart >= r.IntervalEnd || r.RxBytes < 0 || r.TxBytes < 0 {
		return "", nil, ErrInvalid
	}
	conn, err := c.buffer.db.Conn(ctx)
	if err != nil {
		return "", nil, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return "", nil, err
	}
	committed := false
	defer func() {
		if !committed {
			conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	var stateGen, stateEpoch, stateSeq, stateRx, stateTx int64
	var stateEnd string
	err = conn.QueryRowContext(ctx, `SELECT credential_generation,counter_epoch,last_seq,last_rx,last_tx,last_interval_end
 FROM usage_counter_state WHERE node_id=? AND profile_id=? AND credential_id=? AND protocol=?`,
		r.NodeID, r.ProfileID, r.CredentialID, string(protocol)).Scan(&stateGen, &stateEpoch, &stateSeq, &stateRx, &stateTx, &stateEnd)
	hasState := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", nil, err
	}
	epoch := r.CounterEpoch
	seq := r.Seq
	var gap *Gap
	switch {
	case !hasState:
		// First reading starts a new epoch.
	case stateGen != r.CredentialGeneration:
		// New credential generation starts a new epoch in the same state key.
		epoch = r.CounterEpoch
	case r.CounterEpoch > stateEpoch:
		// Adapter explicitly advanced its counter epoch.
		epoch = r.CounterEpoch
	case r.CounterEpoch == stateEpoch:
		if r.RxBytes < stateRx || r.TxBytes < stateTx {
			epoch = stateEpoch + 1
		} else {
			epoch = stateEpoch
		}
	default: // r.CounterEpoch < stateEpoch: adapter did not know about the synthetic epoch increment
		epoch = stateEpoch
		if r.RxBytes < stateRx || r.TxBytes < stateTx {
			epoch = stateEpoch + 1
		}
	}
	reset := hasState && epoch != stateEpoch
	if !reset && hasState && seq <= stateSeq {
		// Duplicate or replayed reading; no new sample and no synthetic zero.
		if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
			return "", nil, err
		}
		committed = true
		return "skipped", nil, nil
	}
	if reset {
		// The previous epoch's last sample is already in the outbox; a new epoch
		// starts from the current reading without losing confirmed delta.
		if seq <= stateSeq && r.CredentialGeneration == stateGen {
			seq = 0
		}
	}
	if hasState && !reset && (seq > stateSeq+1 || (stateEnd != "" && r.IntervalStart != stateEnd)) {
		g := Gap{
			NodeID: r.NodeID, ProfileID: r.ProfileID, CredentialID: r.CredentialID,
			CredentialGeneration: r.CredentialGeneration, CounterEpoch: epoch,
			SeqFrom: stateSeq + 1, SeqTo: r.Seq - 1,
			IntervalStart: stateEnd, IntervalEnd: r.IntervalStart,
			Reason: "missing_interval", CreatedAt: now.UTC().Format(time.RFC3339),
		}
		if g.SeqFrom > g.SeqTo {
			g.SeqFrom, g.SeqTo = stateSeq+1, r.Seq
		}
		res, err := conn.ExecContext(ctx, `INSERT INTO usage_local_gaps(node_id,profile_id,credential_id,credential_generation,counter_epoch,seq_from,seq_to,interval_start,interval_end,reason,created_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, g.NodeID, g.ProfileID, g.CredentialID, g.CredentialGeneration, g.CounterEpoch, g.SeqFrom, g.SeqTo, g.IntervalStart, g.IntervalEnd, g.Reason, g.CreatedAt)
		if err != nil {
			return "", nil, err
		}
		g.GapID, _ = res.LastInsertId()
		gap = &g
	}
	receivedAt := r.ReceivedAt
	if receivedAt == "" {
		receivedAt = now.UTC().Format(time.RFC3339)
	}
	sampleID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%s|%s|%s|%s|%s|%d|%d|%d|%s|%s",
		r.NodeID, r.ServerID, r.ProfileID, r.CredentialID, string(protocol), r.CredentialGeneration, epoch, seq, r.IntervalStart, r.IntervalEnd))).String()
	sample := Sample{
		SampleID: sampleID, NodeID: r.NodeID, ServerID: r.ServerID, AccountID: r.AccountID,
		ProfileID: r.ProfileID, CredentialID: r.CredentialID, CredentialGeneration: r.CredentialGeneration,
		Protocol: protocol, CounterEpoch: epoch, Seq: seq, IntervalStart: r.IntervalStart,
		IntervalEnd: r.IntervalEnd, RxBytes: r.RxBytes, TxBytes: r.TxBytes, ReceivedAt: receivedAt,
	}
	raw, err := json.Marshal(sample)
	if err != nil {
		return "", nil, err
	}
	res, err := conn.ExecContext(ctx, `INSERT INTO usage_outbox(sample_id,payload_json,created_at) VALUES(?,?,?) ON CONFLICT(sample_id) DO NOTHING`,
		sample.SampleID, string(raw), now.UTC().Format(time.RFC3339))
	if err != nil {
		return "", nil, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return "", nil, err
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO usage_counter_state(node_id,profile_id,credential_id,protocol,credential_generation,counter_epoch,last_seq,last_rx,last_tx,last_interval_end)
 VALUES(?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(node_id,profile_id,credential_id,protocol) DO UPDATE SET
 credential_generation=excluded.credential_generation,counter_epoch=excluded.counter_epoch,last_seq=excluded.last_seq,
 last_rx=excluded.last_rx,last_tx=excluded.last_tx,last_interval_end=excluded.last_interval_end`,
		r.NodeID, r.ProfileID, r.CredentialID, string(protocol), r.CredentialGeneration, epoch, seq, r.RxBytes, r.TxBytes, r.IntervalEnd); err != nil {
		return "", nil, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return "", nil, err
	}
	committed = true
	if affected == 0 {
		return "skipped", gap, nil
	}
	return "enqueued", gap, nil
}
