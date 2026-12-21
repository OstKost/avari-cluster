package usage

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
)

const ProfileScale = 1_000_000

var (
	ErrPeriodNotFound = errors.New("usage period not found")
	ErrPeriodConflict = errors.New("usage period version conflict")
)

var msk = time.FixedZone("MSK", 3*60*60)

// PeriodForTime returns the billing period id (YYYY-MM) in Europe/Moscow.
func PeriodForTime(t time.Time) string { return t.In(msk).Format("2006-01") }

type AggregateRow struct {
	PeriodID      string
	AccountID     string
	ProfileID     string
	ServerID      string
	Protocol      Protocol
	TrafficRx     int64
	TrafficTx     int64
	ActiveSeconds int64
	UpdateVersion int64
}

type IngestRejected struct {
	SampleID string
	Code     string
}

type IngestResult struct {
	Accepted []string
	Rejected []IngestRejected
}

type PeriodView struct {
	PeriodID             string      `json:"period_id"`
	State                PeriodState `json:"state"`
	ProfilesAverage      int64       `json:"profiles_average_micros,omitempty"`
	ActiveProfileSeconds int64       `json:"active_profile_seconds"`
	TrafficBytesRx       int64       `json:"traffic_bytes_rx"`
	TrafficBytesTx       int64       `json:"traffic_bytes_tx"`
	UsedServersCount     int64       `json:"used_servers_count"`
	SourceVersion        string      `json:"source_version"`
}

type AdminCoverage struct {
	NodeID               string      `json:"node_id"`
	ProfileID            string      `json:"profile_id"`
	CredentialGeneration int64       `json:"credential_generation"`
	ExpectedFrom         string      `json:"expected_from"`
	ExpectedTo           string      `json:"expected_to"`
	State                PeriodState `json:"state"`
	Reason               string      `json:"reason"`
}

type AdminPeriodView struct {
	PeriodID      string          `json:"period_id"`
	State         PeriodState     `json:"state"`
	SourceVersion string          `json:"source_version"`
	Version       int64           `json:"version"`
	Complete      bool            `json:"complete"`
	Coverage      []AdminCoverage `json:"coverage"`
	Rows          []AggregateRow  `json:"rows"`
}

type ReconcileAdjustment struct {
	AccountID  string `json:"account_id"`
	ProfileID  string `json:"profile_id,omitempty"`
	DeltaBytes int64  `json:"delta_bytes"`
	Reason     string `json:"reason"`
}

type ReconcileRequest struct {
	PeriodID        string
	OperationID     string
	ExpectedVersion int64
	ActorID         string
	Adjustments     []ReconcileAdjustment
}

type ReconcileResult struct {
	PeriodID      string   `json:"period_id"`
	Version       int64    `json:"version"`
	AdjustmentIDs []string `json:"adjustment_ids"`
}

type Service struct{ store *Store }

func NewService(store *Store) (*Service, error) {
	if store == nil {
		return nil, ErrInvalid
	}
	return &Service{store: store}, nil
}

func (s *Service) Store() *Store { return s.store }

// IngestBatch accepts samples idempotently and updates period aggregates.
func (s *Store) IngestBatch(ctx context.Context, nodeID, batchID string, samples []Sample) (IngestResult, error) {
	if !validString(nodeID) || !validString(batchID) {
		return IngestResult{}, ErrInvalid
	}
	result := IngestResult{Accepted: make([]string, 0, len(samples))}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return IngestResult{}, err
	}
	defer tx.Rollback()
	for _, sample := range samples {
		if sample.NodeID != nodeID || !validSample(sample) {
			result.Rejected = append(result.Rejected, IngestRejected{SampleID: sample.SampleID, Code: "invalid"})
			continue
		}
		rows, err := tx.ExecContext(ctx, `INSERT INTO usage_samples(
 sample_id,node_id,server_id,account_id,profile_id,credential_id,credential_generation,
 protocol,counter_epoch,seq,interval_start,interval_end,rx_bytes,tx_bytes,received_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(sample_id) DO NOTHING`,
			sample.SampleID, sample.NodeID, sample.ServerID, sample.AccountID, sample.ProfileID,
			sample.CredentialID, sample.CredentialGeneration, string(sample.Protocol), sample.CounterEpoch,
			sample.Seq, sample.IntervalStart, sample.IntervalEnd, sample.RxBytes, sample.TxBytes, sample.ReceivedAt)
		if err != nil {
			return IngestResult{}, err
		}
		affected, err := rows.RowsAffected()
		if err != nil {
			return IngestResult{}, err
		}
		if affected == 0 {
			var existing Sample
			var protocol string
			err := tx.QueryRowContext(ctx, `SELECT sample_id,node_id,server_id,account_id,profile_id,
 credential_id,credential_generation,protocol,counter_epoch,seq,interval_start,interval_end,
 rx_bytes,tx_bytes,received_at FROM usage_samples WHERE sample_id=?`, sample.SampleID).Scan(
				&existing.SampleID, &existing.NodeID, &existing.ServerID, &existing.AccountID,
				&existing.ProfileID, &existing.CredentialID, &existing.CredentialGeneration, &protocol,
				&existing.CounterEpoch, &existing.Seq, &existing.IntervalStart, &existing.IntervalEnd,
				&existing.RxBytes, &existing.TxBytes, &existing.ReceivedAt)
			if err != nil {
				return IngestResult{}, err
			}
			existing.Protocol = Protocol(protocol)
			if existing != sample {
				result.Rejected = append(result.Rejected, IngestRejected{SampleID: sample.SampleID, Code: "conflict"})
				continue
			}
			result.Accepted = append(result.Accepted, sample.SampleID)
			continue
		}
		// Compute delta against the previous sample in the same counter epoch.
		var prevRx, prevTx int64
		err = tx.QueryRowContext(ctx, `SELECT rx_bytes,tx_bytes FROM usage_samples
 WHERE sample_id<>? AND node_id=? AND profile_id=? AND credential_id=? AND credential_generation=?
   AND protocol=? AND counter_epoch=? AND seq<? ORDER BY seq DESC LIMIT 1`,
			sample.SampleID, sample.NodeID, sample.ProfileID, sample.CredentialID,
			sample.CredentialGeneration, string(sample.Protocol), sample.CounterEpoch, sample.Seq).Scan(&prevRx, &prevTx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return IngestResult{}, err
		}
		deltaRx, deltaTx := sample.RxBytes-prevRx, sample.TxBytes-prevTx
		if deltaRx < 0 {
			deltaRx = 0
		}
		if deltaTx < 0 {
			deltaTx = 0
		}
		start, err1 := time.Parse(time.RFC3339, sample.IntervalStart)
		end, err2 := time.Parse(time.RFC3339, sample.IntervalEnd)
		var active int64
		if err1 == nil && err2 == nil && end.After(start) {
			active = int64(end.Sub(start).Seconds())
		}
		periodID := PeriodForTime(start)
		if err1 != nil {
			periodID = PeriodForTime(time.Now())
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO usage_aggregates(
 period_id,account_id,profile_id,server_id,protocol,traffic_bytes_rx,traffic_bytes_tx,active_seconds,update_version)
 VALUES(?,?,?,?,?,?,?,?,1)
 ON CONFLICT(period_id,account_id,profile_id,server_id,protocol) DO UPDATE SET
 traffic_bytes_rx=traffic_bytes_rx+excluded.traffic_bytes_rx,
 traffic_bytes_tx=traffic_bytes_tx+excluded.traffic_bytes_tx,
 active_seconds=active_seconds+excluded.active_seconds,
 update_version=usage_aggregates.update_version+1`,
			periodID, sample.AccountID, sample.ProfileID, sample.ServerID, string(sample.Protocol), deltaRx, deltaTx, active)
		if err != nil {
			return IngestResult{}, err
		}
		result.Accepted = append(result.Accepted, sample.SampleID)
	}
	if err := tx.Commit(); err != nil {
		return IngestResult{}, err
	}
	return result, nil
}

func (s *Store) Aggregates(ctx context.Context, periodID, accountID string) ([]AggregateRow, error) {
	if !validString(periodID) {
		return nil, ErrInvalid
	}
	query := `SELECT period_id,account_id,profile_id,server_id,protocol,traffic_bytes_rx,traffic_bytes_tx,active_seconds,update_version
 FROM usage_aggregates WHERE period_id=?`
	args := []any{periodID}
	if accountID != "" {
		query += ` AND account_id=?`
		args = append(args, accountID)
	}
	query += ` ORDER BY account_id,profile_id,server_id,protocol`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AggregateRow, 0)
	for rows.Next() {
		var row AggregateRow
		var protocol string
		if err := rows.Scan(&row.PeriodID, &row.AccountID, &row.ProfileID, &row.ServerID, &protocol,
			&row.TrafficRx, &row.TrafficTx, &row.ActiveSeconds, &row.UpdateVersion); err != nil {
			return nil, err
		}
		row.Protocol = Protocol(protocol)
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s *Store) Coverage(ctx context.Context, periodID string) ([]Coverage, error) {
	if !validString(periodID) {
		return nil, ErrInvalid
	}
	rows, err := s.db.QueryContext(ctx, `SELECT period_id,node_id,profile_id,credential_generation,
 expected_from,expected_to,state,reason FROM usage_coverage WHERE period_id=? ORDER BY node_id,profile_id,credential_generation`, periodID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Coverage, 0)
	for rows.Next() {
		var c Coverage
		var state string
		if err := rows.Scan(&c.PeriodID, &c.NodeID, &c.ProfileID, &c.CredentialGeneration,
			&c.ExpectedFrom, &c.ExpectedTo, &state, &c.Reason); err != nil {
			return nil, err
		}
		c.State = PeriodState(state)
		out = append(out, c)
	}
	return out, rows.Err()
}

// OwnPeriod returns an aggregated view for one account. It never returns
// another account's rows.
func (s *Service) OwnPeriod(ctx context.Context, accountID, periodID string) (PeriodView, error) {
	if !validString(accountID) || !validString(periodID) {
		return PeriodView{}, ErrInvalid
	}
	rows, err := s.store.Aggregates(ctx, periodID, accountID)
	if err != nil {
		return PeriodView{}, err
	}
	participants := make(map[string]struct{})
	view := PeriodView{PeriodID: periodID, State: StateUnknown}
	for _, row := range rows {
		view.TrafficBytesRx += row.TrafficRx
		view.TrafficBytesTx += row.TrafficTx
		view.ActiveProfileSeconds += row.ActiveSeconds
		if row.ActiveSeconds > 0 {
			view.ProfilesAverage += (row.ActiveSeconds * ProfileScale) / 2_592_000 // 30-day month
		}
		participants[row.ServerID] = struct{}{}
	}
	view.UsedServersCount = int64(len(participants))
	summary, err := s.store.PeriodSummary(ctx, periodID)
	if err == nil {
		view.State, view.SourceVersion = summary.State, summary.SourceVersion
	} else if !errors.Is(err, sql.ErrNoRows) {
		return PeriodView{}, err
	}
	return view, nil
}

// AdminPeriod returns period completeness and all aggregate rows.
func (s *Service) AdminPeriod(ctx context.Context, periodID string) (AdminPeriodView, error) {
	if !validString(periodID) {
		return AdminPeriodView{}, ErrInvalid
	}
	view := AdminPeriodView{PeriodID: periodID, State: StateUnknown}
	summary, err := s.store.PeriodSummary(ctx, periodID)
	if err == nil {
		view.State, view.SourceVersion, view.Version = summary.State, summary.SourceVersion, summary.Version
	} else if !errors.Is(err, sql.ErrNoRows) {
		return AdminPeriodView{}, err
	}
	coverage, err := s.store.Coverage(ctx, periodID)
	if err != nil {
		return AdminPeriodView{}, err
	}
	for _, c := range coverage {
		view.Coverage = append(view.Coverage, AdminCoverage{
			NodeID: c.NodeID, ProfileID: c.ProfileID, CredentialGeneration: c.CredentialGeneration,
			ExpectedFrom: c.ExpectedFrom, ExpectedTo: c.ExpectedTo, State: c.State, Reason: c.Reason,
		})
	}
	rows, err := s.store.Aggregates(ctx, periodID, "")
	if err != nil {
		return AdminPeriodView{}, err
	}
	view.Rows = rows
	complete, err := s.store.PeriodComplete(ctx, periodID)
	if err != nil {
		return AdminPeriodView{}, err
	}
	view.Complete = complete
	return view, nil
}

// Reconcile stores audited adjustments for an incomplete period and advances
// the period state version without rewriting usage_samples.
func (s *Service) Reconcile(ctx context.Context, req ReconcileRequest) (ReconcileResult, error) {
	if !validString(req.PeriodID) || !validString(req.OperationID) || !validString(req.ActorID) || req.ExpectedVersion < 0 || len(req.Adjustments) == 0 {
		return ReconcileResult{}, ErrInvalid
	}
	for _, a := range req.Adjustments {
		if !validString(a.AccountID) || a.DeltaBytes == 0 || !validString(a.Reason) {
			return ReconcileResult{}, ErrInvalid
		}
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return ReconcileResult{}, err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339)
	summary, err := scanPeriodSummary(tx.QueryRowContext(ctx, `SELECT period_id,state,source_version,computed_at,version FROM usage_period_state WHERE period_id=?`, req.PeriodID))
	if errors.Is(err, sql.ErrNoRows) {
		if req.ExpectedVersion != 0 {
			return ReconcileResult{}, ErrPeriodConflict
		}
		summary = PeriodSummary{PeriodID: req.PeriodID, State: StateIncomplete, SourceVersion: "reconcile", ComputedAt: time.Now().UTC().Format(time.RFC3339), Version: 0}
	} else if err != nil {
		return ReconcileResult{}, err
	}
	// Check idempotent replay of the same reconcile operation before comparing
	// expected_version with the already advanced period version.
	existingCount := 0
	allMatch := true
	ids := make([]string, 0, len(req.Adjustments))
	for i, a := range req.Adjustments {
		adjustmentID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(req.OperationID+"/"+strconv.Itoa(i))).String()
		ids = append(ids, adjustmentID)
		var existingAccount, existingProfile, existingReason string
		var existingDelta int64
		err := tx.QueryRowContext(ctx, `SELECT account_id,COALESCE(profile_id,''),delta_bytes,reason FROM usage_adjustments WHERE adjustment_id=?`, adjustmentID).Scan(&existingAccount, &existingProfile, &existingDelta, &existingReason)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return ReconcileResult{}, err
		}
		existingCount++
		if existingAccount != a.AccountID || existingProfile != a.ProfileID || existingDelta != a.DeltaBytes || existingReason != a.Reason {
			allMatch = false
		}
	}
	if existingCount > 0 {
		if existingCount == len(req.Adjustments) && allMatch {
			return ReconcileResult{PeriodID: req.PeriodID, Version: summary.Version, AdjustmentIDs: ids}, nil
		}
		return ReconcileResult{}, ErrPeriodConflict
	}
	if summary.Version != req.ExpectedVersion {
		return ReconcileResult{}, ErrPeriodConflict
	}
	result := ReconcileResult{PeriodID: req.PeriodID}
	for i, a := range req.Adjustments {
		adjustmentID := ids[i]
		opID := req.OperationID
		if len(req.Adjustments) > 1 {
			opID = req.OperationID + "#" + strconv.Itoa(i)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO usage_adjustments(adjustment_id,period_id,account_id,profile_id,delta_bytes,reason,actor_id,operation_id,created_at)
 VALUES(?,?,?,?,?,?,?,?,?)`, adjustmentID, req.PeriodID, a.AccountID, nullableString(a.ProfileID), a.DeltaBytes, a.Reason, req.ActorID, opID, now)
		if err != nil {
			return ReconcileResult{}, err
		}
		result.AdjustmentIDs = append(result.AdjustmentIDs, adjustmentID)
	}
	newVersion := summary.Version + 1
	// Keep current state or open an unknown state if it was absent; a subsequent
	// explicit complete state can only be set after all coverage is verified.
	state := summary.State
	if summary.Version == 0 {
		state = StateUnknown
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO usage_period_state(period_id,state,source_version,computed_at,version)
 VALUES(?,?,?,?,?)
 ON CONFLICT(period_id) DO UPDATE SET state=excluded.state,computed_at=excluded.computed_at,version=excluded.version`,
		req.PeriodID, string(state), "reconcile:"+req.OperationID, now, newVersion)
	if err != nil {
		return ReconcileResult{}, err
	}
	result.Version = newVersion
	if err := tx.Commit(); err != nil {
		return ReconcileResult{}, err
	}
	return result, nil
}

func scanPeriodSummary(row interface{ Scan(...any) error }) (PeriodSummary, error) {
	var summary PeriodSummary
	var state string
	err := row.Scan(&summary.PeriodID, &state, &summary.SourceVersion, &summary.ComputedAt, &summary.Version)
	summary.State = PeriodState(state)
	return summary, err
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Helper for tests and future reconciliation tooling to inspect adjustments.
func (s *Store) Adjustments(ctx context.Context, periodID string) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT adjustment_id,account_id,COALESCE(profile_id,''),delta_bytes,reason,actor_id,operation_id,created_at FROM usage_adjustments WHERE period_id=? ORDER BY created_at,adjustment_id`, periodID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id, account, profile, reason, actor, op, at string
		var delta int64
		if err := rows.Scan(&id, &account, &profile, &delta, &reason, &actor, &op, &at); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"adjustment_id": id, "account_id": account, "profile_id": profile, "delta_bytes": delta, "reason": reason, "actor_id": actor, "operation_id": op, "created_at": at})
	}
	return out, rows.Err()
}
