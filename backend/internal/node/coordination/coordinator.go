// Package coordination drives bounded peer synchronization and runtime work.
package coordination

import (
	"context"
	"errors"
	"fmt"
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
	peer                                     Peer
	trustCursor, commandCursor, resultCursor int64
}
type Coordinator struct {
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
	c := &Coordinator{local: local, store: store, commands: commandReceiver, trust: trustReceiver, results: results, runtime: worker, limit: limit, peerTimeout: peerTimeout}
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

// RunOnce processes at most one page per stream and peer, then one runtime
// page. Individual failures do not prevent unrelated peers or local runtime
// work. Every completed scan restarts from zero, allowing safe redelivery.
func (c *Coordinator) RunOnce(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var failures []error
	if err := c.receiveCommands(ctx, c.store, &c.localCursor); err != nil {
		failures = append(failures, fmt.Errorf("local commands: %w", err))
	}
	for i := range c.peers {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		p := &c.peers[i]
		peerCtx, cancel := context.WithTimeout(ctx, c.peerTimeout)
		cursor, err := trust.SyncEvents(peerCtx, p.peer.Client, c.trust, p.trustCursor, c.limit)
		p.trustCursor = cursor
		if err != nil {
			cancel()
			failures = append(failures, fmt.Errorf("peer %s trust sync: %w", p.peer.ID, err))
			continue
		}
		if err := c.receiveCommands(peerCtx, p.peer.Client, &p.commandCursor); err != nil {
			failures = append(failures, fmt.Errorf("peer %s commands: %w", p.peer.ID, err))
		}
		if err := c.receiveResults(peerCtx, p); err != nil {
			failures = append(failures, fmt.Errorf("peer %s results: %w", p.peer.ID, err))
		}
		cancel()
	}
	cursor, err := c.runtime.RunBatch(ctx, c.runtimeCursor, c.limit)
	c.runtimeCursor = cursor
	if err != nil {
		failures = append(failures, fmt.Errorf("runtime: %w", err))
	}
	return errors.Join(failures...)
}

func (c *Coordinator) receiveCommands(ctx context.Context, source commands.PendingSource, position *int64) error {
	page, err := source.ListPending(ctx, c.local, *position, c.limit)
	if err != nil {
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
		if _, err := c.commands.Submit(ctx, item.Command, item.Envelope); err != nil {
			failures = append(failures, fmt.Errorf("accept command: %w", err))
			continue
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
			failures = append(failures, fmt.Errorf("get owner result: %w", err))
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
		if err := c.RunOnce(ctx); err != nil && ctx.Err() == nil {
			onError(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
