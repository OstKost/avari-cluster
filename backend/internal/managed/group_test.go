package managed

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type stub struct{ p *profiles.Profile }

func (s *stub) Ensure(_ context.Context, _ string, p profiles.Profile) error { s.p = &p; return nil }
func (s *stub) Observe(_ context.Context, id string) (*profiles.Profile, error) {
	if s.p != nil && s.p.ID == id {
		return s.p, nil
	}
	return nil, nil
}
func (s *stub) Export(context.Context, profiles.Profile) ([]byte, error) {
	return []byte(s.p.Protocol), nil
}
func (s *stub) Recover(context.Context) error { return nil }
func (s *stub) Close() error                  { return nil }

func TestProtocolDispatch(t *testing.T) {
	a, b := &stub{}, &stub{}
	g := Group{Adapters: map[string]Adapter{"awg": a, "hy2": b}}
	if !slices.Equal(g.Protocols(), []string{"awg", "hy2"}) {
		t.Fatal(g.Protocols())
	}
	p := profiles.Profile{ID: "first", OwnerID: "b", Version: 1, Protocol: "hy2"}
	if e := g.Ensure(t.Context(), "op", p); e != nil || a.p != nil || b.p == nil {
		t.Fatal(e)
	}
	if data, e := g.Export(t.Context(), p); e != nil || string(data) != "hy2" {
		t.Fatal(e)
	}
	p.Protocol = "awg"
	if e := g.Ensure(t.Context(), "other", p); !errors.Is(e, ErrUnsupported) || a.p != nil {
		t.Fatal("cross-protocol reuse")
	}
	p.ID = "second"
	if e := g.Ensure(t.Context(), "next", p); e != nil {
		t.Fatal(e)
	}
	if got, e := g.Observe(t.Context(), "second"); e != nil || got == nil || *got != p {
		t.Fatal(got, e)
	}
	p.Protocol = "unknown"
	if _, e := g.Export(t.Context(), p); !errors.Is(e, ErrUnsupported) {
		t.Fatal(e)
	}
}

func TestExportRequiresUniqueExactObservation(t *testing.T) {
	p := profiles.Profile{ID: "first", OwnerID: "b", Version: 1, Protocol: "awg"}
	a, b := &stub{&p}, &stub{}
	g := Group{Adapters: map[string]Adapter{"awg": a, "hy2": b}}
	deny := func(want profiles.Profile) {
		t.Helper()
		if data, err := g.Export(t.Context(), want); err == nil || data != nil {
			t.Fatal("unexpected configuration")
		}
	}
	wrong := p
	wrong.OwnerID = "other"
	deny(wrong)
	other := p
	other.Protocol = "hy2"
	b.p = &other
	deny(p)
	b.p = nil
	p.Version = 2
	p.Revoked = true
	deny(p)
}

type countingAdapter struct {
	stub
	reads int
}

func (a *countingAdapter) Observe(ctx context.Context, id string) (*profiles.Profile, error) {
	a.reads++
	return a.stub.Observe(ctx, id)
}
func TestConcurrentExportSerializesAdapterAccess(t *testing.T) {
	p := profiles.Profile{ID: "first", OwnerID: "b", Version: 1, Protocol: "awg"}
	a := &countingAdapter{stub: stub{&p}}
	g := Group{Adapters: map[string]Adapter{"awg": a}}
	done := make(chan error, 32)
	for range cap(done) {
		go func() { _, err := g.Export(t.Context(), p); done <- err }()
	}
	for range cap(done) {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if a.reads != cap(done) {
		t.Fatal(a.reads)
	}
}

func (s *stub) ProfileCount(context.Context) (int64, error) {
	if s.p == nil {
		return 0, nil
	}
	return 1, nil
}

func TestCountIncludesRevokedAcrossAdapters(t *testing.T) {
	g := Group{Adapters: map[string]Adapter{"awg": &stub{p: &profiles.Profile{ID: "a", Revoked: true}}, "hy2": &stub{p: &profiles.Profile{ID: "b"}}}}
	if n, err := g.ProfileCount(t.Context()); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}
