// Package usage implements the M19 Usage Accounting storage contract from ADR-031.
package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Protocol string

const (
	ProtocolAWG          Protocol = "awg"
	ProtocolHy2          Protocol = "hy2"
	ProtocolMieru        Protocol = "mieru"
	ProtocolVLESSReality Protocol = "vless-reality"
)

type PeriodState string

const (
	StateComplete   PeriodState = "complete"
	StateIncomplete PeriodState = "incomplete"
	StateUnknown    PeriodState = "unknown"
)

var (
	ErrInvalid        = errors.New("invalid usage input")
	ErrSampleConflict = errors.New("usage sample conflict")
)

type Sample struct {
	SampleID             string
	NodeID               string
	ServerID             string
	AccountID            string
	ProfileID            string
	CredentialID         string
	CredentialGeneration int64
	Protocol             Protocol
	CounterEpoch         int64
	Seq                  int64
	IntervalStart        string
	IntervalEnd          string
	RxBytes              int64
	TxBytes              int64
	ReceivedAt           string
}

type Coverage struct {
	PeriodID             string
	NodeID               string
	ProfileID            string
	CredentialGeneration int64
	ExpectedFrom         string
	ExpectedTo           string
	State                PeriodState
	Reason               string
}

type PeriodSummary struct {
	PeriodID      string
	State         PeriodState
	SourceVersion string
	ComputedAt    string
	Version       int64
}

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS usage_samples (
  sample_id TEXT PRIMARY KEY NOT NULL,
  node_id TEXT NOT NULL,
  server_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  credential_id TEXT NOT NULL,
  credential_generation INTEGER NOT NULL CHECK (credential_generation >= 0),
  protocol TEXT NOT NULL CHECK (protocol IN ('awg','hy2','mieru','vless-reality')),
  counter_epoch INTEGER NOT NULL CHECK (counter_epoch >= 0),
  seq INTEGER NOT NULL CHECK (seq >= 0),
  interval_start TEXT NOT NULL,
  interval_end TEXT NOT NULL,
  rx_bytes INTEGER NOT NULL CHECK (rx_bytes >= 0),
  tx_bytes INTEGER NOT NULL CHECK (tx_bytes >= 0),
  received_at TEXT NOT NULL,
  UNIQUE (node_id, profile_id, credential_generation, counter_epoch, seq, sample_id)
);
CREATE TRIGGER IF NOT EXISTS usage_samples_immutable
BEFORE UPDATE ON usage_samples
BEGIN
  SELECT RAISE(ABORT, 'usage_samples are immutable');
END;

CREATE TABLE IF NOT EXISTS usage_aggregates (
  period_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  server_id TEXT NOT NULL,
  protocol TEXT NOT NULL CHECK (protocol IN ('awg','hy2','mieru','vless-reality')),
  traffic_bytes_rx INTEGER NOT NULL CHECK (traffic_bytes_rx >= 0),
  traffic_bytes_tx INTEGER NOT NULL CHECK (traffic_bytes_tx >= 0),
  active_seconds INTEGER NOT NULL CHECK (active_seconds >= 0),
  update_version INTEGER NOT NULL CHECK (update_version >= 1),
  PRIMARY KEY (period_id, account_id, profile_id, server_id, protocol)
);

CREATE TABLE IF NOT EXISTS usage_period_state (
  period_id TEXT PRIMARY KEY NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('complete','incomplete','unknown')),
  source_version TEXT NOT NULL,
  computed_at TEXT NOT NULL,
  version INTEGER NOT NULL CHECK (version >= 1)
);

CREATE TABLE IF NOT EXISTS usage_coverage (
  period_id TEXT NOT NULL,
  node_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  credential_generation INTEGER NOT NULL CHECK (credential_generation >= 0),
  expected_from TEXT NOT NULL,
  expected_to TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('complete','incomplete','unknown')),
  reason TEXT NOT NULL,
  PRIMARY KEY (period_id, node_id, profile_id, credential_generation)
);

CREATE TABLE IF NOT EXISTS usage_adjustments (
  adjustment_id TEXT PRIMARY KEY NOT NULL,
  period_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  profile_id TEXT,
  delta_bytes INTEGER NOT NULL,
  reason TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  operation_id TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL
);
`

func validString(s string) bool {
	return s != "" && strings.TrimSpace(s) == s
}

func validProtocol(p Protocol) bool {
	switch p {
	case ProtocolAWG, ProtocolHy2, ProtocolMieru, ProtocolVLESSReality:
		return true
	}
	return false
}

func validState(s PeriodState) bool {
	switch s {
	case StateComplete, StateIncomplete, StateUnknown:
		return true
	}
	return false
}

func validSample(s Sample) bool {
	return validString(s.SampleID) && validString(s.NodeID) && validString(s.ServerID) &&
		validString(s.AccountID) && validString(s.ProfileID) && validString(s.CredentialID) &&
		validProtocol(s.Protocol) && s.CredentialGeneration >= 0 && s.CounterEpoch >= 0 &&
		s.Seq >= 0 && validString(s.IntervalStart) && validString(s.IntervalEnd) &&
		s.IntervalStart < s.IntervalEnd && s.RxBytes >= 0 && s.TxBytes >= 0 && validString(s.ReceivedAt)
}

func Open(ctx context.Context, db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("usage schema: %w", err)
	}
	return &Store{db: db}, nil
}

// IngestSample stores an immutable sample idempotently by SampleID. It returns
// created=true only on the first accepted write. Repeating the same sample
// returns created=false; a different payload under the same ID conflicts.
func (s *Store) IngestSample(ctx context.Context, sample Sample) (created bool, err error) {
	if !validSample(sample) {
		return false, ErrInvalid
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO usage_samples(
 sample_id,node_id,server_id,account_id,profile_id,credential_id,credential_generation,
 protocol,counter_epoch,seq,interval_start,interval_end,rx_bytes,tx_bytes,received_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(sample_id) DO NOTHING`,
		sample.SampleID, sample.NodeID, sample.ServerID, sample.AccountID, sample.ProfileID,
		sample.CredentialID, sample.CredentialGeneration, string(sample.Protocol), sample.CounterEpoch,
		sample.Seq, sample.IntervalStart, sample.IntervalEnd, sample.RxBytes, sample.TxBytes, sample.ReceivedAt)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if rows == 1 {
		return true, nil
	}
	existing, err := s.Sample(ctx, sample.SampleID)
	if err != nil {
		return false, err
	}
	if existing != sample {
		return false, ErrSampleConflict
	}
	return false, nil
}

func (s *Store) Sample(ctx context.Context, sampleID string) (Sample, error) {
	if !validString(sampleID) {
		return Sample{}, ErrInvalid
	}
	var sample Sample
	var protocol string
	err := s.db.QueryRowContext(ctx, `SELECT sample_id,node_id,server_id,account_id,profile_id,
 credential_id,credential_generation,protocol,counter_epoch,seq,interval_start,interval_end,
 rx_bytes,tx_bytes,received_at FROM usage_samples WHERE sample_id=?`, sampleID).Scan(
		&sample.SampleID, &sample.NodeID, &sample.ServerID, &sample.AccountID, &sample.ProfileID,
		&sample.CredentialID, &sample.CredentialGeneration, &protocol, &sample.CounterEpoch,
		&sample.Seq, &sample.IntervalStart, &sample.IntervalEnd, &sample.RxBytes, &sample.TxBytes,
		&sample.ReceivedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Sample{}, sql.ErrNoRows
	}
	sample.Protocol = Protocol(protocol)
	return sample, err
}

func (s *Store) SetPeriodState(ctx context.Context, periodID string, state PeriodState, sourceVersion string, computedAt time.Time) (PeriodSummary, error) {
	if !validString(periodID) || !validState(state) || !validString(sourceVersion) {
		return PeriodSummary{}, ErrInvalid
	}
	if computedAt.IsZero() {
		computedAt = time.Now().UTC()
	}
	var summary PeriodSummary
	var storedState string
	err := s.db.QueryRowContext(ctx, `INSERT INTO usage_period_state(period_id,state,source_version,computed_at,version)
 VALUES(?,?,?,?,1)
 ON CONFLICT(period_id) DO UPDATE SET state=excluded.state,source_version=excluded.source_version,
 computed_at=excluded.computed_at,version=usage_period_state.version+1
 RETURNING period_id,state,source_version,computed_at,version`,
		periodID, string(state), sourceVersion, computedAt.UTC().Format(time.RFC3339)).Scan(
		&summary.PeriodID, &storedState, &summary.SourceVersion, &summary.ComputedAt, &summary.Version)
	if err != nil {
		return PeriodSummary{}, err
	}
	summary.State = PeriodState(storedState)
	return summary, nil
}

func (s *Store) PeriodSummary(ctx context.Context, periodID string) (PeriodSummary, error) {
	if !validString(periodID) {
		return PeriodSummary{}, ErrInvalid
	}
	var summary PeriodSummary
	var state string
	err := s.db.QueryRowContext(ctx, `SELECT period_id,state,source_version,computed_at,version
 FROM usage_period_state WHERE period_id=?`, periodID).Scan(
		&summary.PeriodID, &state, &summary.SourceVersion, &summary.ComputedAt, &summary.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return PeriodSummary{}, sql.ErrNoRows
	}
	summary.State = PeriodState(state)
	return summary, err
}

// UpsertCoverage replaces the coverage record for one credential generation.
func (s *Store) UpsertCoverage(ctx context.Context, coverage Coverage) error {
	if !validString(coverage.PeriodID) || !validString(coverage.NodeID) ||
		!validString(coverage.ProfileID) || coverage.CredentialGeneration < 0 ||
		!validString(coverage.ExpectedFrom) || !validString(coverage.ExpectedTo) ||
		coverage.ExpectedFrom >= coverage.ExpectedTo || !validState(coverage.State) ||
		!validString(coverage.Reason) {
		return ErrInvalid
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO usage_coverage(
 period_id,node_id,profile_id,credential_generation,expected_from,expected_to,state,reason)
 VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(period_id,node_id,profile_id,credential_generation) DO UPDATE SET
 expected_from=excluded.expected_from,expected_to=excluded.expected_to,state=excluded.state,reason=excluded.reason`,
		coverage.PeriodID, coverage.NodeID, coverage.ProfileID, coverage.CredentialGeneration,
		coverage.ExpectedFrom, coverage.ExpectedTo, string(coverage.State), coverage.Reason)
	return err
}

// PeriodComplete reports whether the period is explicitly complete and has no
// coverage gaps. A missing state is never treated as complete.
func (s *Store) PeriodComplete(ctx context.Context, periodID string) (bool, error) {
	if !validString(periodID) {
		return false, ErrInvalid
	}
	var state string
	err := s.db.QueryRowContext(ctx, `SELECT state FROM usage_period_state WHERE period_id=?`, periodID).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if state != string(StateComplete) {
		return false, nil
	}
	var gaps int
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_coverage
 WHERE period_id=? AND state <> 'complete'`, periodID).Scan(&gaps)
	return gaps == 0, err
}
