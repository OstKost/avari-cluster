package usage

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	clusterv1 "github.com/OstKost/avari-cluster/backend/gen/cluster/v1"
)

func sampleFor(id, account, profile string, seq int64, start, end string, rx, tx int64) Sample {
	return Sample{
		SampleID: id, NodeID: "node-a", ServerID: "entry-a", AccountID: account,
		ProfileID: profile, CredentialID: "cred-" + profile, CredentialGeneration: 1,
		Protocol: ProtocolAWG, CounterEpoch: 0, Seq: seq, IntervalStart: start,
		IntervalEnd: end, RxBytes: rx, TxBytes: tx, ReceivedAt: end,
	}
}

func TestIngestAggregationAndCompleteness(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	store, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store)
	if err != nil {
		t.Fatal(err)
	}
	s1 := sampleFor("s1", "acc-1", "prof-1", 1, "2026-12-01T00:00:00Z", "2026-12-01T00:01:00Z", 100, 50)
	s2 := sampleFor("s2", "acc-1", "prof-1", 2, "2026-12-01T00:01:00Z", "2026-12-01T00:02:00Z", 160, 90)
	// New counter epoch after reset: its first reading counts from zero baseline.
	s3 := sampleFor("s3", "acc-1", "prof-1", 1, "2026-12-01T00:02:00Z", "2026-12-01T00:03:00Z", 10, 5)
	s3.CounterEpoch = 1
	s4 := sampleFor("s4", "acc-2", "prof-2", 1, "2026-12-01T00:00:00Z", "2026-12-01T00:01:00Z", 40, 20)
	result, err := store.IngestBatch(ctx, "node-a", "batch-1", []Sample{s1, s2, s3, s4})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Accepted) != 4 || len(result.Rejected) != 0 {
		t.Fatalf("ingest result: %+v", result)
	}
	rows, err := store.Aggregates(ctx, "2026-12", "acc-1")
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	row := rows[0]
	if row.TrafficRx != 170 || row.TrafficTx != 95 || row.ActiveSeconds != 180 || row.UpdateVersion != 3 {
		t.Fatalf("aggregate acc-1: %+v", row)
	}
	// Idempotent batch replay does not double-count aggregates.
	result, err = store.IngestBatch(ctx, "node-a", "batch-1", []Sample{s1, s2, s3, s4})
	if err != nil || len(result.Accepted) != 4 {
		t.Fatalf("replay result=%+v err=%v", result, err)
	}
	rows, _ = store.Aggregates(ctx, "2026-12", "acc-1")
	if rows[0].TrafficRx != 170 || rows[0].UpdateVersion != 3 {
		t.Fatalf("aggregate changed on replay: %+v", rows[0])
	}
	// Conflicting sample under same ID is rejected and does not change aggregate.
	conflict := s2
	conflict.RxBytes = 9999
	result, err = store.IngestBatch(ctx, "node-a", "batch-1", []Sample{conflict})
	if err != nil || len(result.Rejected) != 1 || result.Rejected[0].Code != "conflict" {
		t.Fatalf("conflict result=%+v err=%v", result, err)
	}
	invalid := s1
	invalid.NodeID = "node-b"
	result, err = store.IngestBatch(ctx, "node-a", "batch-1", []Sample{invalid})
	if err != nil || len(result.Rejected) != 1 || result.Rejected[0].Code != "invalid" {
		t.Fatalf("invalid result=%+v err=%v", result, err)
	}

	// Own period is scoped to the account; admin sees all rows.
	own, err := service.OwnPeriod(ctx, "acc-1", "2026-12")
	if err != nil || own.TrafficBytesRx != 170 || own.TrafficBytesTx != 95 {
		t.Fatalf("own period: %+v err=%v", own, err)
	}
	admin, err := service.AdminPeriod(ctx, "2026-12")
	if err != nil || len(admin.Rows) != 2 || admin.State != StateUnknown || admin.Complete {
		t.Fatalf("admin period: %+v err=%v", admin, err)
	}
	// Complete state alone with an incomplete coverage gap is not complete.
	if _, err := store.SetPeriodState(ctx, "2026-12", StateComplete, "v1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertCoverage(ctx, Coverage{
		PeriodID: "2026-12", NodeID: "node-a", ProfileID: "prof-1", CredentialGeneration: 1,
		ExpectedFrom: "2026-12-01T00:00:00Z", ExpectedTo: "2026-12-01T00:03:00Z",
		State: StateIncomplete, Reason: "gap",
	}); err != nil {
		t.Fatal(err)
	}
	if complete, err := store.PeriodComplete(ctx, "2026-12"); err != nil || complete {
		t.Fatalf("incomplete coverage: complete=%v err=%v", complete, err)
	}
}

func TestReconcileAuditedIdempotentAndVersioned(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	store, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.IngestBatch(ctx, "node-a", "b1", []Sample{
		sampleFor("s1", "acc-1", "prof-1", 1, "2026-12-01T00:00:00Z", "2026-12-01T00:01:00Z", 100, 50),
	}); err != nil {
		t.Fatal(err)
	}
	summary, err := store.SetPeriodState(ctx, "2026-12", StateIncomplete, "v1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	req := ReconcileRequest{
		PeriodID: "2026-12", OperationID: "op-reconcile-1", ExpectedVersion: summary.Version,
		ActorID: "admin-1",
		Adjustments: []ReconcileAdjustment{
			{AccountID: "acc-1", ProfileID: "prof-1", DeltaBytes: 50, Reason: "missing interval verified"},
			{AccountID: "acc-2", DeltaBytes: 100, Reason: "second adjustment"},
		},
	}
	result, err := service.Reconcile(ctx, req)
	if err != nil || len(result.AdjustmentIDs) != 2 || result.Version != summary.Version+1 {
		t.Fatalf("reconcile: %+v err=%v", result, err)
	}
	// Samples are not rewritten.
	var sampleCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_samples`).Scan(&sampleCount); err != nil || sampleCount != 1 {
		t.Fatalf("sample count=%d err=%v", sampleCount, err)
	}
	adjustments, err := store.Adjustments(ctx, "2026-12")
	if err != nil || len(adjustments) != 2 || adjustments[0]["actor_id"] != "admin-1" {
		t.Fatalf("adjustments=%v err=%v", adjustments, err)
	}
	// Repeat with the same operation payload is idempotent.
	second, err := service.Reconcile(ctx, req)
	if err != nil || len(second.AdjustmentIDs) != 2 || second.AdjustmentIDs[0] != result.AdjustmentIDs[0] || second.Version != result.Version {
		t.Fatalf("repeat reconcile: %+v err=%v", second, err)
	}
	// Stale expected version conflicts.
	stale := req
	stale.OperationID = "op-reconcile-2"
	stale.Adjustments = []ReconcileAdjustment{{AccountID: "acc-1", DeltaBytes: 1, Reason: "x"}}
	if _, err := service.Reconcile(ctx, stale); !errors.Is(err, ErrPeriodConflict) {
		t.Fatalf("expected period conflict, got %v", err)
	}
	// Invalid input is rejected.
	if _, err := service.Reconcile(ctx, ReconcileRequest{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
	// After coverage is marked complete and period state set complete, close can proceed.
	if err := store.UpsertCoverage(ctx, Coverage{
		PeriodID: "2026-12", NodeID: "node-a", ProfileID: "prof-1", CredentialGeneration: 1,
		ExpectedFrom: "2026-12-01T00:00:00Z", ExpectedTo: "2026-12-01T00:01:00Z",
		State: StateComplete, Reason: "verified",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPeriodState(ctx, "2026-12", StateComplete, "v2", time.Now()); err != nil {
		t.Fatal(err)
	}
	if complete, err := store.PeriodComplete(ctx, "2026-12"); err != nil || !complete {
		t.Fatalf("period complete: %v %v", complete, err)
	}
	state, version, err := service.PeriodState(ctx, "2026-12")
	if err != nil || state != StateComplete || version != summary.Version+2 {
		t.Fatalf("period state=%s version=%d err=%v", state, version, err)
	}
}

func TestUsageGRPCServer(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	store, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store)
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewGRPCServer(service)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.IngestSamples(ctx, &clusterv1.IngestSamplesRequest{
		NodeId: "node-a", BatchId: "b1",
		Samples: []*clusterv1.UsageSample{{
			SampleId: "s1", NodeId: "node-a", ServerId: "entry-a", AccountId: "acc-1",
			ProfileId: "prof-1", CredentialId: "cred-1", CredentialGeneration: 1,
			Protocol: "awg", CounterEpoch: 0, Seq: 1,
			IntervalStart: "2026-12-01T00:00:00Z", IntervalEnd: "2026-12-01T00:01:00Z",
			RxBytes: 10, TxBytes: 20, ReceivedAt: "2026-12-01T00:01:00Z",
		}},
	})
	if err != nil || len(resp.AcceptedIds) != 1 {
		t.Fatalf("grpc ingest: %+v err=%v", resp, err)
	}
	summary, err := server.GetPeriodSummary(ctx, &clusterv1.GetPeriodSummaryRequest{PeriodId: "2026-12", AccountId: "acc-1"})
	if err != nil || len(summary.Rows) != 1 || summary.Rows[0].TrafficBytesRx != 10 {
		t.Fatalf("grpc summary: %+v err=%v", summary, err)
	}
	// Check state method handles absent period as unknown.
	state, version, err := service.PeriodState(ctx, "2026-11")
	if err != nil || state != StateUnknown || version != 0 {
		t.Fatalf("absent period: %s %d %v", state, version, err)
	}
	_ = sql.ErrNoRows
}
