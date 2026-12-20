package main

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/lab/fakegate"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

// Hold the first successful Ensure after commit. The test kills only the
// owner process, leaving the independent runtime intact and no response sent.
type heldReply struct {
	*fakegate.Gate
	committed chan struct{}
	target    string
	calls     atomic.Int32
}

func (g *heldReply) Ensure(ctx context.Context, id string, p profiles.Profile) error {
	if g.target != "" && id != g.target {
		return g.Gate.Ensure(ctx, id, p)
	}
	n := g.calls.Add(1)
	if err := g.Gate.Ensure(ctx, id, p); err != nil {
		return err
	}
	if n == 1 {
		close(g.committed)
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func TestDistributedReplay(t *testing.T) { runCluster(t, distributed) }
