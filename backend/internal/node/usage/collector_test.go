package usage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func openBufferDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "buffer.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

type fakeAdapter struct {
	protocol Protocol
	readings []Reading
}

func (f *fakeAdapter) Protocol() Protocol { return f.protocol }
func (f *fakeAdapter) ReadCounters(context.Context, time.Time) ([]Reading, error) {
	return f.readings, nil
}

func baseReading(seq int64, start, end string, rx, tx int64) Reading {
	return Reading{
		NodeID: "node-a", ServerID: "entry-a", AccountID: "acc-1", ProfileID: "prof-1",
		CredentialID: "cred-1", CredentialGeneration: 1, CounterEpoch: 0, Seq: seq,
		IntervalStart: start, IntervalEnd: end, RxBytes: rx, TxBytes: tx,
	}
}

func TestCollectorCounterResetGenerationAndGap(t *testing.T) {
	ctx := context.Background()
	buffer, err := OpenBuffer(ctx, openBufferDB(t))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	r1 := baseReading(1, "2026-12-01T00:00:00Z", "2026-12-01T00:01:00Z", 100, 200)
	r2 := baseReading(2, "2026-12-01T00:01:00Z", "2026-12-01T00:02:00Z", 150, 260)
	// Counter decrease: rx drops below the previous value -> new counter epoch.
	r3 := baseReading(3, "2026-12-01T00:02:00Z", "2026-12-01T00:03:00Z", 10, 20)
	// Missing interval: seq jumps from 3 to 5 and interval_start skips a window;
	// a gap is recorded instead of a zero sample.
	r4 := baseReading(5, "2026-12-01T00:05:00Z", "2026-12-01T00:06:00Z", 30, 40)
	// Generation change starts a new counter state/epoch.
	r5 := baseReading(1, "2026-12-01T00:06:00Z", "2026-12-01T00:07:00Z", 5, 6)
	r5.CredentialGeneration = 2
	adapter := &fakeAdapter{protocol: ProtocolAWG, readings: []Reading{r1, r2, r3, r4, r5}}
	collector, err := NewCollector("node-a", buffer, adapter)
	if err != nil {
		t.Fatal(err)
	}
	// Collect sequentially so the gap detection sees each interval boundary.
	all := []Reading{r1, r2, r3, r4, r5}
	for i := range 5 {
		adapter.readings = []Reading{all[i]}
		res, err := collector.CollectOnce(ctx, now.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatalf("collect %d: %v", i, err)
		}
		if i == 3 && len(res.Gaps) != 1 {
			t.Fatalf("expected one gap at reading 4: %+v", res)
		}
		if i == 2 {
			pending, err := buffer.Pending(ctx, 10)
			if err != nil {
				t.Fatal(err)
			}
			last := pending[len(pending)-1]
			if last.CounterEpoch != 1 {
				t.Fatalf("counter reset must open epoch 1, got %d", last.CounterEpoch)
			}
		}
	}
	pending, err := buffer.Pending(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 5 {
		t.Fatalf("pending samples=%d want 5 (no zero sample for gap)", len(pending))
	}
	// Last generation sample must be accepted separately, and earlier samples remain.
	if pending[4].CredentialGeneration != 2 {
		t.Fatalf("generation change sample: %+v", pending[4])
	}
	// Duplicate reading is skipped, not duplicated.
	res, err := collector.CollectOnce(ctx, now)
	if err != nil || res.Skipped != 1 {
		t.Fatalf("duplicate reading: %+v err=%v", res, err)
	}
	gaps, err := buffer.OpenGaps(ctx, 10)
	if err != nil || len(gaps) != 1 {
		t.Fatalf("gaps=%v err=%v", gaps, err)
	}
	if gaps[0].Reason != "missing_interval" || gaps[0].SeqFrom != 4 || gaps[0].SeqTo != 4 {
		t.Fatalf("unexpected gap: %+v", gaps[0])
	}
}

func TestBufferDurableIdempotentAndRetry(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "buffer.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	buffer, err := OpenBuffer(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	s := sample("s-1")
	created, err := buffer.Enqueue(ctx, s)
	if err != nil || !created {
		t.Fatalf("enqueue: created=%v err=%v", created, err)
	}
	created, err = buffer.Enqueue(ctx, s)
	if err != nil || created {
		t.Fatalf("repeat enqueue: created=%v err=%v", created, err)
	}
	conflict := s
	conflict.RxBytes++
	if _, err := buffer.Enqueue(ctx, conflict); !errors.Is(err, ErrOutboxConflict) {
		t.Fatalf("expected outbox conflict, got %v", err)
	}
	if err := buffer.RecordAttempt(ctx, s.SampleID, "connection refused"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// Reopen: pending sample survives a restart and can be delivered later.
	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	buffer, err = OpenBuffer(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := buffer.Pending(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0] != s {
		t.Fatalf("pending after restart: %+v err=%v", pending, err)
	}
	var attempts int
	var lastError string
	if err := db.QueryRowContext(ctx, `SELECT attempts,last_error FROM usage_outbox WHERE sample_id=?`, s.SampleID).Scan(&attempts, &lastError); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 || lastError != "connection refused" {
		t.Fatalf("attempts=%d lastError=%q", attempts, lastError)
	}
	if err := buffer.MarkDelivered(ctx, []string{s.SampleID}); err != nil {
		t.Fatal(err)
	}
	if n, err := buffer.PendingCount(ctx); err != nil || n != 0 {
		t.Fatalf("pending count=%d err=%v", n, err)
	}
}
