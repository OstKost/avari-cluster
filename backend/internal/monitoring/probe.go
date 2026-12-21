package monitoring

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ProbeConfig configures a bounded local Probe queue. Observations are
// persisted in memory and delivered to Collector when available; a full queue
// drops the oldest entries and reports the drop as an explicit gap marker.
type ProbeConfig struct {
	ID           string
	NodeID       string
	Point        string
	CollectorURL string
	Token        string
	QueueSize    int
	Client       *http.Client
	Now          func() time.Time
}

type Probe struct {
	id, nodeID, point, collectorURL, token string
	client                                 *http.Client
	now                                    func() time.Time
	mu                                     sync.Mutex
	queue                                  []Observation
	max                                    int
	dropped                                int
	seq                                    uint64
}

func NewProbe(cfg ProbeConfig) (*Probe, error) {
	if cfg.ID == "" || len(cfg.ID) > 128 || cfg.Point == "" || len(cfg.Point) > 128 || cfg.CollectorURL == "" || cfg.Token == "" {
		return nil, ErrInvalid
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = 100
	}
	if cfg.QueueSize > 10000 {
		return nil, ErrInvalid
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	return &Probe{id: cfg.ID, nodeID: cfg.NodeID, point: cfg.Point, collectorURL: strings.TrimRight(cfg.CollectorURL, "/"), token: cfg.Token, client: client, now: cfg.Now, max: cfg.QueueSize}, nil
}

func (p *Probe) nextID() string {
	p.seq++
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s-%d-%s", p.id, p.seq, hex.EncodeToString(b[:]))
}

// Observe records an observation locally and tries to deliver the queue. A
// Collector outage never blocks VPN/runtime operations: the observation stays
// in the bounded queue (or the oldest is dropped) and delivery resumes later.
func (p *Probe) Observe(ctx context.Context, o Observation) {
	now := p.now()
	if o.ID == "" {
		o.ID = p.nextID()
	}
	o.ProbeID = p.id
	if o.Point == "" {
		o.Point = p.point
	}
	if o.ObservedAt.IsZero() {
		o.ObservedAt = now
	}
	p.mu.Lock()
	if len(p.queue) >= p.max {
		drop := len(p.queue) - p.max + 1
		p.queue = append([]Observation(nil), p.queue[drop:]...)
		p.dropped += drop
	}
	p.queue = append(p.queue, o)
	p.mu.Unlock()
	_ = p.Flush(ctx)
}

// Flush delivers queued observations. On success the queue is cleared; on
// failure entries remain queued for the next attempt.
func (p *Probe) Flush(ctx context.Context) error {
	p.mu.Lock()
	if len(p.queue) == 0 && p.dropped == 0 {
		p.mu.Unlock()
		return nil
	}
	queuedLen := len(p.queue)
	batch := append([]Observation(nil), p.queue...)
	dropped := p.dropped
	if dropped > 0 {
		batch = append(batch, Observation{
			ID:         p.nextID(),
			ProbeID:    p.id,
			Point:      p.point,
			CheckType:  "gap",
			Status:     StatusUnknown,
			ObservedAt: p.now(),
			Detail:     fmt.Sprintf("dropped=%d", dropped),
		})
	}
	p.mu.Unlock()
	body, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.collectorURL+"/api/v1/monitoring/observations", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.token)
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusAccepted {
		return fmt.Errorf("collector rejected observations: %d", resp.StatusCode)
	}
	p.mu.Lock()
	// Keep observations added concurrently while the request was in flight.
	if queuedLen > len(p.queue) {
		queuedLen = len(p.queue)
	}
	p.queue = append([]Observation(nil), p.queue[queuedLen:]...)
	p.dropped = 0
	p.mu.Unlock()
	return nil
}

func (p *Probe) Heartbeat(ctx context.Context) error {
	raw, err := json.Marshal(Heartbeat{ProbeID: p.id, NodeID: p.nodeID, SentAt: p.now()})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.collectorURL+"/api/v1/monitoring/heartbeat", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.token)
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("collector rejected heartbeat: %d", resp.StatusCode)
	}
	return nil
}

// SetCollectorURL updates the collector endpoint after recovery/switch.
func (p *Probe) SetCollectorURL(url string) { p.collectorURL = strings.TrimRight(url, "/") }

// QueueLen reports queued observations for diagnostics/tests.
func (p *Probe) QueueLen() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.queue)
}

var ErrCollectorUnavailable = errors.New("collector unavailable")
