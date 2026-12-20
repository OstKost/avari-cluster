package coordination

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/ownerresult"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type retryFixture struct {
	commands.PendingReceiver
	trust.EventReceiver
	ResultReceiver
	calls, local int
	fail         string
}

func (f *retryFixture) ListSignedEvents(context.Context, int64, int) ([]trust.SignedEvent, error) {
	f.calls++
	if f.fail == "events" {
		return nil, errors.New("offline")
	}
	return nil, nil
}
func (f *retryFixture) ListPending(context.Context, string, int64, int) ([]commands.PendingCommand, error) {
	if f.fail == "commands" {
		return nil, errors.New("offline")
	}
	return nil, nil
}
func (f *retryFixture) ListAwaitingResults(_ context.Context, _ string, after int64, _ int) ([]commands.AwaitingResult, error) {
	return []commands.AwaitingResult{{Cursor: after + 1, OperationID: "op"}}, nil
}
func (f *retryFixture) GetOwnerResult(context.Context, string, string) (string, error) {
	if f.fail == "results" {
		return "", errors.New("offline")
	}
	return "", ownerresult.ErrNotReady
}
func (f *retryFixture) RunBatch(context.Context, int64, int) (int64, error) { f.local++; return 0, nil }

func TestIndependentPeerRetry(t *testing.T) {
	for _, stage := range []string{"events", "commands", "results"} {
		t.Run(stage, func(t *testing.T) {
			local, good, bad := &retryFixture{}, &retryFixture{}, &retryFixture{fail: stage}
			c, e := New("a", local, local, local, local, local, []Peer{{"b", bad}, {"c", good}}, 10, time.Second)
			if e != nil {
				t.Fatal(e)
			}
			now := time.Unix(100, 0)
			c.now = func() time.Time { return now }
			c.jitter = func(d time.Duration) time.Duration { return d }
			tick := func(failed bool) {
				t.Helper()
				err := c.runOnce(context.Background(), true)
				if (err != nil) != failed {
					t.Fatalf("expected failure=%v, got %v", failed, err)
				}
			}
			for i, delay := range []time.Duration{2, 4, 8, 8} {
				tick(true)
				now = now.Add(delay*time.Second - time.Millisecond)
				tick(false)
				if bad.calls != i+1 || good.calls != 2*(i+1) || local.local != good.calls {
					t.Fatalf("calls bad=%d good=%d local=%d", bad.calls, good.calls, local.local)
				}
				now = now.Add(time.Millisecond)
			}
			bad.fail = ""
			tick(false)
			tick(false)
			if bad.calls != 6 {
				t.Fatalf("healthy peer throttled: %d", bad.calls)
			}
			bad.fail = stage
			tick(true)
			now = now.Add(2 * time.Second)
			tick(true)
			if bad.calls != 8 {
				t.Fatal("did not reset backoff")
			}
		})
	}
}

func TestRetryJitterAndCancellation(t *testing.T) {
	f := &retryFixture{}
	c, e := New("a", f, f, f, f, f, []Peer{{"b", f}}, 1, time.Second)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Unix(100, 0)
	c.now = func() time.Time { return now }
	p := &c.peers[0]
	for _, seconds := range []int{2, 4, 8, 8, 8} {
		c.failed(p)
		d := p.retryAt.Sub(now)
		cap := time.Duration(seconds) * time.Second
		if d < cap/2 || d >= cap {
			t.Fatalf("jitter %v outside [%v,%v)", d, cap/2, cap)
		}
	}
	before := p.retryAt
	now = now.Add(time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !errors.Is(c.runOnce(ctx, true), context.Canceled) || f.calls != 0 || !p.retryAt.Equal(before) {
		t.Fatal("cancelled cycle changed peer state")
	}
}

type retryHistory struct {
	*retryFixture
	tokens  []string
	reads   []int64
	applied []string
	reject  bool
}

func (h *retryHistory) ListSignedEvents(ctx context.Context, after int64, limit int) ([]trust.SignedEvent, error) {
	h.reads = append(h.reads, after)
	if after >= int64(len(h.tokens)) {
		return nil, nil
	}
	return []trust.SignedEvent{{Cursor: after + 1, Envelope: h.tokens[after]}}, nil
}
func (h *retryHistory) ApplySigned(ctx context.Context, token string) error {
	if h.reject {
		return errors.New("local write failed")
	}
	h.applied = append(h.applied, token)
	return nil
}
func TestTrustCursorAndLocalRetry(t *testing.T) {
	h := &retryHistory{retryFixture: &retryFixture{}, tokens: []string{"a", "b", "c", "d", "e"}, reject: true}
	c, err := New("b", h, h, h, h, h, []Peer{{"a", h}}, 1, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return time.Unix(1, 0) }
	tick := func() error {
		t.Helper()
		before := len(h.reads)
		err := c.runOnce(context.Background(), true)
		if len(h.reads)-before > trustPagesPerCycle {
			t.Fatal("unbounded trust scan")
		}
		return err
	}
	if tick() == nil || c.peers[0].backoff != 0 {
		t.Fatal("local error throttled peer")
	}
	h.reject = false
	for i := 0; i < 2; i++ {
		if err := tick(); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.applied) != 5 {
		t.Fatalf("history not resumed: %v", h.applied)
	}
	h.reads = nil
	if err := tick(); err != nil {
		t.Fatal(err)
	}
	if len(h.applied) != 5 || len(h.reads) == 0 || h.reads[0] == 0 {
		t.Fatalf("rescanned unchanged history: %v", h.reads)
	}
	h.tokens = append(h.tokens, "f")
	if err := tick(); err != nil {
		t.Fatal(err)
	}
	if len(h.applied) != 6 || h.applied[5] != "f" {
		t.Fatalf("missed append: %v", h.applied)
	}
	h.tokens = []string{"a", "replacement"}
	if err := tick(); err != nil {
		t.Fatal(err)
	}
	if h.applied[len(h.applied)-1] != "replacement" {
		t.Fatal("missed source rewind")
	}
}

type brokenPages struct{ *retryFixture }

var errPage = errors.New("page unavailable")

func (brokenPages) GetSnapshot(context.Context, int64, int) (string, error) { return "", errPage }
func (brokenPages) PullSnapshot(ctx context.Context, _ string, client ownerresult.SnapshotClient, limit int) error {
	_, err := client.GetSnapshot(ctx, 0, limit)
	return err
}

func TestSnapshotFailureDoesNotBackOffTrust(t *testing.T) {
	local, remote := brokenPages{&retryFixture{}}, brokenPages{&retryFixture{}}
	c, err := New("a", local, local, local, local, local, []Peer{{"b", remote}}, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return time.Unix(100, 0) }
	for range 2 {
		if err := c.runOnce(t.Context(), true); !errors.Is(err, errPage) {
			t.Fatal(err)
		}
	}
	if remote.calls != 2 || local.local != 2 {
		t.Fatalf("trust calls=%d runtime calls=%d", remote.calls, local.local)
	}
}
