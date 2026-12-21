// Package managed dispatches local runtime commands by immutable profile protocol.
package managed

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
)

type Adapter interface {
	runtime.Gate
	Export(context.Context, profiles.Profile) ([]byte, error)
	ProfileCount(context.Context) (int64, error)
	Recover(context.Context) error
	Close() error
}

// Group owns a fixed adapter map. Configure it before the first call.
type Group struct {
	mu       sync.Mutex
	Adapters map[string]Adapter
}

var ErrUnsupported = errors.New("unsupported or conflicting runtime protocol")

func (g *Group) Protocols() []string {
	names := make([]string, 0, len(g.Adapters))
	for name := range g.Adapters {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
func (g *Group) Ensure(ctx context.Context, id string, p profiles.Profile) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	target := g.Adapters[p.Protocol]
	if target == nil {
		return ErrUnsupported
	}
	if p.Version == 1 {
		for protocol, other := range g.Adapters {
			if protocol == p.Protocol {
				continue
			}
			existing, e := other.Observe(ctx, p.ID)
			if e != nil {
				return e
			}
			if existing != nil {
				return ErrUnsupported
			}
		}
	}
	return target.Ensure(ctx, id, p)
}
func (g *Group) Observe(ctx context.Context, id string) (*profiles.Profile, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.observe(ctx, id)
}
func (g *Group) observe(ctx context.Context, id string) (*profiles.Profile, error) {
	var found *profiles.Profile
	for protocol, a := range g.Adapters {
		p, e := a.Observe(ctx, id)
		if e != nil {
			return nil, e
		}
		if p != nil {
			if found != nil || p.Protocol != protocol || p.ID != id {
				return nil, ErrUnsupported
			}
			found = p
		}
	}
	return found, nil
}
func (g *Group) Export(ctx context.Context, p profiles.Profile) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := g.Adapters[p.Protocol]
	if a == nil || p.Revoked || !p.ValidConfirmed() {
		return nil, ErrUnsupported
	}
	actual, err := g.observe(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if actual == nil || *actual != p {
		return nil, ErrUnsupported
	}
	return a.Export(ctx, p)
}
func (g *Group) Recover(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var err error
	for _, a := range g.Adapters {
		err = errors.Join(err, a.Recover(ctx))
	}
	return err
}
func (g *Group) Close() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var err error
	for _, a := range g.Adapters {
		err = errors.Join(err, a.Close())
	}
	return err
}

func (g *Group) ProfileCount(ctx context.Context) (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var total int64
	for _, a := range g.Adapters {
		n, err := a.ProfileCount(ctx)
		if err != nil {
			return 0, err
		}
		if n < 0 || total+n < total {
			return 0, ErrUnsupported
		}
		total += n
	}
	return total, nil
}
