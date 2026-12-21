package usage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	clusterv1 "github.com/OstKost/avari-cluster/backend/gen/cluster/v1"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func sample(id string) Sample {
	return Sample{
		SampleID: id, NodeID: "node-a", ServerID: "entry-a", AccountID: "acc-1",
		ProfileID: "prof-1", CredentialID: "cred-1", CredentialGeneration: 1,
		Protocol: ProtocolAWG, CounterEpoch: 0, Seq: 1,
		IntervalStart: "2026-12-01T00:00:00Z", IntervalEnd: "2026-12-01T00:01:00Z",
		RxBytes: 1024, TxBytes: 2048, ReceivedAt: "2026-12-01T00:01:02Z",
	}
}

func TestUsageSchemaAndIdempotentSamples(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "usage.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	store, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	// Repeated Open must be idempotent.
	if _, err := Open(ctx, db); err != nil {
		t.Fatalf("reopen schema: %v", err)
	}
	s := sample("s-1")
	created, err := store.IngestSample(ctx, s)
	if err != nil || !created {
		t.Fatalf("first ingest: created=%v err=%v", created, err)
	}
	created, err = store.IngestSample(ctx, s)
	if err != nil || created {
		t.Fatalf("repeat ingest: created=%v err=%v", created, err)
	}
	conflict := s
	conflict.RxBytes = 9999
	if _, err := store.IngestSample(ctx, conflict); !errors.Is(err, ErrSampleConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	if _, err := store.IngestSample(ctx, Sample{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid sample, got %v", err)
	}

	if _, err := db.ExecContext(ctx, `UPDATE usage_samples SET rx_bytes=1 WHERE sample_id='s-1'`); err == nil {
		t.Fatal("usage_samples update must be rejected")
	}

	// CHECK constraints reject unknown protocol and negative counters.
	if _, err := db.ExecContext(ctx, `INSERT INTO usage_samples(
 sample_id,node_id,server_id,account_id,profile_id,credential_id,credential_generation,
 protocol,counter_epoch,seq,interval_start,interval_end,rx_bytes,tx_bytes,received_at)
 VALUES('bad','n','s','a','p','c',1,'unknown',0,0,'2026-01-01T00:00:00Z','2026-01-01T00:01:00Z',0,0,'now')`); err == nil {
		t.Fatal("unknown protocol must be rejected by CHECK")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO usage_period_state(period_id,state,source_version,computed_at,version)
 VALUES('2026-12','bogus','v1','now',1)`); err == nil {
		t.Fatal("unknown period state must be rejected by CHECK")
	}

	// State and coverage completeness survive restart.
	summary, err := store.SetPeriodState(ctx, "2026-12", StateComplete, "v1", time.Unix(1, 0))
	if err != nil || summary.Version != 1 {
		t.Fatalf("set state: %+v err=%v", summary, err)
	}
	if err := store.UpsertCoverage(ctx, Coverage{
		PeriodID: "2026-12", NodeID: "node-a", ProfileID: "prof-1", CredentialGeneration: 1,
		ExpectedFrom: "2026-12-01T00:00:00Z", ExpectedTo: "2026-12-01T00:01:00Z",
		State: StateIncomplete, Reason: "gap",
	}); err != nil {
		t.Fatal(err)
	}
	if complete, err := store.PeriodComplete(ctx, "2026-12"); err != nil || complete {
		t.Fatalf("period with gap must not be complete: complete=%v err=%v", complete, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	store, err = Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Sample(ctx, "s-1")
	if err != nil || got != s {
		t.Fatalf("sample after restart: got=%+v err=%v", got, err)
	}
	summary, err = store.PeriodSummary(ctx, "2026-12")
	if err != nil || summary.State != StateComplete || summary.Version != 1 {
		t.Fatalf("summary after restart: %+v err=%v", summary, err)
	}
	if err := store.UpsertCoverage(ctx, Coverage{
		PeriodID: "2026-12", NodeID: "node-a", ProfileID: "prof-1", CredentialGeneration: 1,
		ExpectedFrom: "2026-12-01T00:00:00Z", ExpectedTo: "2026-12-01T00:01:00Z",
		State: StateComplete, Reason: "verified",
	}); err != nil {
		t.Fatal(err)
	}
	if complete, err := store.PeriodComplete(ctx, "2026-12"); err != nil || !complete {
		t.Fatalf("period must be complete: complete=%v err=%v", complete, err)
	}
}

func TestUsageProtoContractRoundTrip(t *testing.T) {
	req := &clusterv1.IngestSamplesRequest{
		NodeId: "node-a", BatchId: "batch-1",
		Samples: []*clusterv1.UsageSample{{
			SampleId: "s-1", NodeId: "node-a", ServerId: "entry-a", AccountId: "acc-1",
			ProfileId: "prof-1", CredentialId: "cred-1", CredentialGeneration: 1,
			Protocol: "awg", CounterEpoch: 0, Seq: 1,
			IntervalStart: "2026-12-01T00:00:00Z", IntervalEnd: "2026-12-01T00:01:00Z",
			RxBytes: 1024, TxBytes: 2048, ReceivedAt: "2026-12-01T00:01:02Z",
		}},
	}
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var decoded clusterv1.IngestSamplesRequest
	if err := proto.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(req, &decoded) {
		t.Fatalf("round trip mismatch: %+v", &decoded)
	}
	resp := &clusterv1.IngestSamplesResponse{
		AcceptedIds: []string{"s-1"},
		Rejected:    []*clusterv1.RejectedSample{{SampleId: "s-2", Code: "conflict"}},
	}
	if _, err := proto.Marshal(resp); err != nil {
		t.Fatal(err)
	}
	summary := &clusterv1.GetPeriodSummaryResponse{
		PeriodId: "2026-12", State: "complete", SourceVersion: "v1",
		Rows: []*clusterv1.UsageAggregateRow{{PeriodId: "2026-12", AccountId: "acc-1", TrafficBytesRx: 1}},
	}
	if _, err := proto.Marshal(summary); err != nil {
		t.Fatal(err)
	}
}
