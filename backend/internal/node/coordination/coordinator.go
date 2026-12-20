// Package coordination drives bounded peer synchronization and runtime work.
package coordination

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/ownerresult"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type PeerClient interface {
	trust.EventSource
	commands.PendingSource
	GetOwnerResult(context.Context, string, string) (string, error)
}
type Peer struct {
	ID     string
	Client PeerClient
}
type ResultStore interface {
	commands.PendingSource
	ListAwaitingResults(context.Context, string, int64, int) ([]commands.AwaitingResult, error)
}
type ResultReceiver interface {
	Import(context.Context, string, string, string) error
}
type RuntimeWorker interface {
	RunBatch(context.Context, int64, int) (int64, error)
}

type peerState struct {
	retryAt                     time.Time
	backoff                     time.Duration
	peer                        Peer
	trustTail                   trust.SignedEvent
	commandCursor, resultCursor int64
}
type Coordinator struct {
	now           func() time.Time
	jitter        func(time.Duration) time.Duration
	mu            sync.Mutex
	local         string
	store         ResultStore
	commands      commands.PendingReceiver
	trust         trust.EventReceiver
	results       ResultReceiver
	runtime       RuntimeWorker
	peers         []peerState
	limit         int
	peerTimeout   time.Duration
	runtimeCursor int64
	localCursor   int64
}

func New(local string, store ResultStore, commandReceiver commands.PendingReceiver, trustReceiver trust.EventReceiver, results ResultReceiver, worker RuntimeWorker, peers []Peer, limit int, peerTimeout time.Duration) (*Coordinator, error) {
	if local == "" || store == nil || commandReceiver == nil || trustReceiver == nil || results == nil || worker == nil || limit < 1 || limit > 16 || peerTimeout <= 0 {
		return nil, errors.New("invalid coordinator configuration")
	}
	c := &Coordinator{now: time.Now, jitter: func(d time.Duration) time.Duration { return d/2 + rand.N(d/2) }, local: local, store: store, commands: commandReceiver, trust: trustReceiver, results: results, runtime: worker, limit: limit, peerTimeout: peerTimeout}
	seen := map[string]bool{}
	for _, p := range peers {
		if p.ID == "" || p.ID == local || p.Client == nil || seen[p.ID] {
			return nil, errors.New("invalid peer configuration")
		}
		seen[p.ID] = true
		c.peers = append(c.peers, peerState{peer: p})
	}
	return c, nil
}

// A page boundary is not the end of the trust stream. Bound work per tick
// and resume a backlog before accepting that peer's commands. The empty page
// only describes this source. Critical grants still require a checkpoint.
const trustPagesPerCycle = 4

// Keep the last verified event as a source-local cursor. Rechecking it
// detects a shorter or replaced tail after restore, without replaying an
// unchanged journal every cycle. An identical tail cannot prove an identical
// prefix: that needs a source epoch/head contract. Critical grants still use
// a signed checkpoint covering the entire history.
func (c *Coordinator) syncTrust(ctx context.Context, p *peerState) (bool, error) {
	budget := trustPagesPerCycle
	if tail := p.trustTail; tail.Cursor > 0 {
		page, err := p.peer.Client.ListSignedEvents(ctx, tail.Cursor-1, 1)
		if err != nil {
			return false, peerFailure{err}
		}
		budget--
		if len(page) != 1 || page[0] != tail {
			p.trustTail = trust.SignedEvent{}
		}
	}
	source := &trustPage{EventSource: p.peer.Client}
	for range budget {
		cursor, err := trust.SyncEvents(ctx, source, c.trust, p.trustTail.Cursor, c.limit)
		if cursor > p.trustTail.Cursor {
			for _, event := range source.events {
				if event.Cursor == cursor {
					p.trustTail = event
					break
				}
			}
		}
		if err != nil {
			return false, err
		}
		if cursor == 0 {
			return true, nil
		}
	}
	return false, nil
}

// Preserve the verified cursor even on a partially applied page. Only the
// source call is a peer failure, never an error writing local trust state.
type trustPage struct {
	trust.EventSource
	events []trust.SignedEvent
}

func (s *trustPage) ListSignedEvents(ctx context.Context, after int64, limit int) ([]trust.SignedEvent, error) {
	events, err := s.EventSource.ListSignedEvents(ctx, after, limit)
	if err != nil {
		return nil, peerFailure{err}
	}
	s.events = events
	return events, nil
}

// Only failed peer calls affect scheduling. Local policy denials, an
// outstanding result and a successful partial scan are not outages.
type peerFailure struct{ cause error }

func (e peerFailure) Error() string { return e.cause.Error() }
func (e peerFailure) Unwrap() error { return e.cause }

func (c *Coordinator) failed(p *peerState) {
	if p.backoff == 0 {
		p.backoff = 2 * time.Second
	} else {
		p.backoff = min(2*p.backoff, 8*time.Second)
	}
	p.retryAt = c.now().Add(c.jitter(p.backoff))
}

// RunOnce gives incoming revocations priority over local and remote decisions.
// A disconnected or catching-up peer does not disable autonomous local
// work under OQ-03. Only verified events already received affect ordinary
// decisions. Later pages can contain revocations we do not yet know about.
// Explicit reconciliation probes peers immediately, including during backoff.
func (c *Coordinator) RunOnce(ctx context.Context) error { return c.runOnce(ctx, false) }

func (c *Coordinator) runOnce(ctx context.Context, scheduled bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var failures []error
	ready := make([]*peerState, 0, len(c.peers))
	for i := range c.peers {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		p := &c.peers[i]
		if scheduled && c.now().Before(p.retryAt) {
			continue
		}
		peerCtx, cancel := context.WithTimeout(ctx, c.peerTimeout)
		complete, err := c.syncTrust(peerCtx, p)
		cancel()
		if err != nil {
			var remote peerFailure
			if ctx.Err() == nil && errors.As(err, &remote) {
				c.failed(p)
			}
			failures = append(failures, fmt.Errorf("peer %s trust sync: %w", p.peer.ID, err))
		} else if complete {
			ready = append(ready, p)
		}
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(append(failures, err)...)
	}
	if err := c.receiveCommands(ctx, c.store, &c.localCursor, nil); err != nil {
		failures = append(failures, fmt.Errorf("local commands: %w", err))
	}
	for _, p := range ready {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		peerCtx, cancel := context.WithTimeout(ctx, c.peerTimeout)
		cmdErr := c.receiveCommands(peerCtx, p.peer.Client, &p.commandCursor, c.commands)
		if err := cmdErr; err != nil {
			failures = append(failures, fmt.Errorf("peer %s commands: %w", p.peer.ID, err))
		}
		resultErr := c.receiveResults(peerCtx, p)
		if err := resultErr; err != nil {
			failures = append(failures, fmt.Errorf("peer %s results: %w", p.peer.ID, err))
		}
		// Snapshot failures must not back off commands or urgent trust updates.
		if client, ok := p.peer.Client.(ownerresult.SnapshotClient); ok && peerCtx.Err() == nil {
			if receiver, ok := c.results.(interface {
				PullSnapshot(context.Context, string, ownerresult.SnapshotClient, int) error
			}); ok {
				if err := receiver.PullSnapshot(peerCtx, p.peer.ID, client, c.limit); err != nil {
					failures = append(failures, fmt.Errorf("peer %s confirmed snapshot: %w", p.peer.ID, err))
				}
			}
		}
		cancel()
		if ctx.Err() == nil {
			var remote peerFailure
			if errors.As(cmdErr, &remote) || errors.As(resultErr, &remote) {
				c.failed(p)
			} else {
				p.retryAt = time.Time{}
				p.backoff = 0
			}
		}
	}
	cursor, err := c.runtime.RunBatch(ctx, c.runtimeCursor, c.limit)
	c.runtimeCursor = cursor
	if err != nil {
		failures = append(failures, fmt.Errorf("runtime: %w", err))
	}
	return errors.Join(failures...)
}

func (c *Coordinator) receiveCommands(ctx context.Context, source commands.PendingSource, position *int64, ingress commands.PendingReceiver) error {
	page, err := source.ListPending(ctx, c.local, *position, c.limit)
	if err != nil {
		if ingress != nil {
			return peerFailure{err}
		}
		return err
	}
	if len(page) > c.limit {
		return errors.New("command page exceeds limit")
	}
	if len(page) == 0 {
		*position = 0
		return nil
	}
	cursor := *position
	var failures []error
	for _, item := range page {
		if item.Cursor <= cursor || item.Command.OwnerID != c.local || item.Command.Validate() != nil || len(item.Envelope) == 0 || len(item.Envelope) > 65536 {
			return errors.Join(append(failures, errors.New("invalid command page"))...)
		}
		cursor = item.Cursor
		*position = cursor
		// Local commands are already durable. Decide rechecks their envelope.
		if ingress != nil {
			if _, err := ingress.Submit(ctx, item.Command, item.Envelope); err != nil {
				failures = append(failures, fmt.Errorf("deliver command: %w", err))
				continue
			}
		}
		if _, err := c.commands.Decide(ctx, item.Command.OperationID); err != nil {
			failures = append(failures, fmt.Errorf("decide command: %w", err))
		}
	}
	return errors.Join(failures...)
}

func (c *Coordinator) receiveResults(ctx context.Context, p *peerState) error {
	items, err := c.store.ListAwaitingResults(ctx, p.peer.ID, p.resultCursor, c.limit)
	if err != nil {
		return err
	}
	if len(items) > c.limit {
		return errors.New("result page exceeds limit")
	}
	if len(items) == 0 {
		p.resultCursor = 0
		return nil
	}
	cursor := p.resultCursor
	var failures []error
	for _, item := range items {
		if item.Cursor <= cursor || item.OperationID == "" {
			return errors.Join(append(failures, errors.New("invalid result page"))...)
		}
		cursor = item.Cursor
		p.resultCursor = cursor
		token, err := p.peer.Client.GetOwnerResult(ctx, p.peer.ID, item.OperationID)
		if errors.Is(err, ownerresult.ErrNotReady) {
			continue
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("get owner result: %w", peerFailure{err}))
			continue
		}
		if err := c.results.Import(ctx, p.peer.ID, item.OperationID, token); err != nil {
			failures = append(failures, fmt.Errorf("import owner result: %w", err))
		}
	}
	return errors.Join(failures...)
}

// Run starts immediately and repeats until cancellation. Errors are reported to
// onError so a temporary peer failure does not stop future retries.
func (c *Coordinator) Run(ctx context.Context, interval time.Duration, onError func(error)) error {
	if interval <= 0 || onError == nil {
		return errors.New("interval and error reporter are required")
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := c.runOnce(ctx, true); err != nil && ctx.Err() == nil {
			onError(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
