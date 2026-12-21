package monitoring

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestObservationsDedupRetentionStaleUnknownAlerts(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)
	c, err := Open(filepath.Join(t.TempDir(), "collector.db"), Config{Retention: time.Hour, StaleAfter: time.Minute, GapAfter: 2 * time.Minute, AlertThreshold: 3, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := &Handler{Collector: c, ProbeTokens: map[string]string{"probe-1": "tok-1", "probe-2": "tok-2"}, APIToken: "api-token"}
	srv := httptest.NewServer(h)
	defer srv.Close()
	p, err := NewProbe(ProbeConfig{ID: "probe-1", NodeID: "node-a", Point: "local", CollectorURL: srv.URL, Token: "tok-1", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	up := Observation{ID: "o-1", ProbeID: "probe-1", Point: "local", CheckType: "runtime", Target: "node-a", Status: StatusUp, ObservedAt: now}
	p.Observe(ctx, up)
	status, err := c.Status(ctx, now)
	if err != nil || len(status) != 1 || status[0].Status != StatusUp || status[0].Freshness != "Fresh" || len(status[0].Checks) != 1 {
		t.Fatalf("status: %+v %v", status, err)
	}
	// Duplicate observation id is idempotent.
	n, err := c.Ingest(ctx, []Observation{up})
	if err != nil || n != 0 {
		t.Fatalf("dedup stored=%d err=%v", n, err)
	}
	hist, err := c.History(ctx, HistoryQuery{ProbeID: "probe-1"})
	if err != nil || len(hist.Observations) != 1 {
		t.Fatalf("history: %+v %v", hist, err)
	}
	// Heartbeat-only probe is Unknown, not a confirmed failure.
	if err := c.Heartbeat(ctx, Heartbeat{ProbeID: "probe-2", NodeID: "node-b", SentAt: now}); err != nil {
		t.Fatal(err)
	}
	status, _ = c.Status(ctx, now)
	var probe2 *ProbeStatus
	for i := range status {
		if status[i].ProbeID == "probe-2" {
			probe2 = &status[i]
		}
	}
	if probe2 == nil || probe2.Status != StatusUnknown || probe2.Freshness != "Fresh" {
		t.Fatalf("unknown probe: %+v", probe2)
	}
	// Three consecutive Down observations open an alert; Up closes it.
	for i := 1; i <= 3; i++ {
		now = now.Add(time.Second)
		p.Observe(ctx, Observation{ID: "down-" + string(rune('0'+i)), CheckType: "runtime", Target: "node-a", Status: StatusDown, ObservedAt: now})
	}
	alerts, err := c.Alerts(ctx, "open")
	if err != nil || len(alerts) != 1 || alerts[0].Reason != "down" {
		t.Fatalf("open alerts: %+v %v", alerts, err)
	}
	now = now.Add(time.Second)
	p.Observe(ctx, Observation{ID: "up-2", CheckType: "runtime", Target: "node-a", Status: StatusUp, ObservedAt: now})
	if open, _ := c.Alerts(ctx, "open"); len(open) != 0 {
		t.Fatalf("alert not closed: %+v", open)
	}
	if closed, _ := c.Alerts(ctx, "closed"); len(closed) != 1 || closed[0].ClosedAt == nil {
		t.Fatalf("closed alerts: %+v", closed)
	}
	// Stale is distinguishable from a confirmed Down failure.
	status, _ = c.Status(ctx, now.Add(2*time.Minute))
	if status[0].Freshness != StatusStale || status[0].Checks[0].Status != StatusStale || status[0].Checks[0].LastKnown != StatusUp {
		t.Fatalf("stale status: %+v", status)
	}
	// Retention removes old observations.
	now = now.Add(2 * time.Hour)
	pruned, err := c.Prune(ctx)
	if err != nil || pruned == 0 {
		t.Fatalf("prune=%d err=%v", pruned, err)
	}
	hist, _ = c.History(ctx, HistoryQuery{ProbeID: "probe-1"})
	if len(hist.Observations) != 0 {
		t.Fatalf("retention left observations: %+v", hist.Observations)
	}
}

func TestCollectorOutageBoundedQueueAndGapRecovery(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)
	c, err := Open(filepath.Join(t.TempDir(), "collector.db"), Config{Retention: time.Hour, StaleAfter: 5 * time.Minute, GapAfter: 30 * time.Second, AlertThreshold: 3, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := &Handler{Collector: c, ProbeTokens: map[string]string{"probe-1": "tok-1"}, APIToken: "api-token", Now: func() time.Time { return now }}
	srv := httptest.NewServer(h)
	p, err := NewProbe(ProbeConfig{ID: "probe-1", Point: "local", CollectorURL: srv.URL, Token: "tok-1", QueueSize: 2, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	p.Observe(ctx, Observation{ID: "before", CheckType: "path", Target: "exit-1", Status: StatusUp, ObservedAt: now})
	if p.QueueLen() != 0 {
		t.Fatalf("initial queue=%d", p.QueueLen())
	}
	srv.Close()
	// Collector is down: observations are buffered, oldest dropped beyond bound.
	for i := 1; i <= 4; i++ {
		now = now.Add(time.Minute)
		p.Observe(ctx, Observation{ID: "during-" + string(rune('0'+i)), CheckType: "path", Target: "exit-1", Status: StatusDown, ObservedAt: now})
	}
	if p.QueueLen() != 2 {
		t.Fatalf("bounded queue=%d", p.QueueLen())
	}
	// Restart Collector on a new listener and flush; gap marker and history are visible.
	srv2 := httptest.NewServer(h)
	defer srv2.Close()
	p.SetCollectorURL(srv2.URL)
	if err := p.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if p.QueueLen() != 0 {
		t.Fatalf("queue after flush=%d", p.QueueLen())
	}
	hist, err := c.History(ctx, HistoryQuery{ProbeID: "probe-1", CheckType: "path"})
	if err != nil || len(hist.Observations) < 2 {
		t.Fatalf("history after recovery: %+v %v", hist, err)
	}
	if len(hist.Gaps) == 0 {
		t.Fatalf("expected visible history gap: %+v", hist)
	}
	foundDrop := false
	histAll, _ := c.History(ctx, HistoryQuery{ProbeID: "probe-1"})
	for _, o := range histAll.Observations {
		if o.CheckType == "gap" && strings.Contains(o.Detail, "dropped=2") {
			foundDrop = true
		}
	}
	if !foundDrop {
		t.Fatalf("gap marker missing: %+v", histAll.Observations)
	}
	// VPN/failover state is local and does not call Collector: probe failures
	// above did not return errors or block Observe.
}

func TestHandlerAuthAndConnectivity(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)
	c, err := Open(filepath.Join(t.TempDir(), "collector.db"), Config{StaleAfter: time.Minute, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := &Handler{Collector: c, ProbeTokens: map[string]string{"probe-1": "tok-1"}, APIToken: "api-token", Now: func() time.Time { return now }}
	srv := httptest.NewServer(h)
	defer srv.Close()
	// Probe token cannot read API; API token can.
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/monitoring/status", nil)
	req.Header.Set("Authorization", "Bearer tok-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("probe read status: %v %v", resp, err)
	}
	resp.Body.Close()
	// Probe identity mismatch is rejected.
	body := `[{"id":"x","probe_id":"probe-2","point":"local","type":"runtime","status":"Up","observed_at":"2023-11-14T22:13:20Z"}]`
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/v1/monitoring/observations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer tok-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("identity mismatch: %v %v", resp, err)
	}
	resp.Body.Close()
	// Valid ingest, heartbeat and connectivity API.
	body = `[{"id":"x","probe_id":"probe-1","point":"entry","type":"datapath","target":"exit-1","status":"Up","observed_at":"2023-11-14T22:13:20Z"}]`
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/v1/monitoring/observations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer tok-1")
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("ingest status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/v1/monitoring/connectivity", nil)
	req.Header.Set("Authorization", "Bearer api-token")
	resp, _ = http.DefaultClient.Do(req)
	var out struct {
		Cells []ConnectivityCell `json:"cells"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&out) != nil || len(out.Cells) != 1 || out.Cells[0].Point != "entry" || out.Cells[0].Status != StatusUp {
		t.Fatalf("connectivity: %d %+v", resp.StatusCode, out)
	}
	resp.Body.Close()
	_ = ctx
}
