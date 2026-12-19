package fakegate

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestMutationIsDurableIdempotentAndVersionFenced(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gate.db")
	g, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	first := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	if err := g.Ensure(ctx, "op-1", first); err != nil {
		t.Fatal(err)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	g, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if err := g.Ensure(ctx, "op-1", first); err != nil {
		t.Fatal(err)
	}
	second := first
	second.Version = 2
	second.Revoked = true
	if err := g.Ensure(ctx, "op-2", second); err != nil {
		t.Fatal(err)
	}
	if err := g.Ensure(ctx, "op-1", first); err != nil {
		t.Fatal(err)
	}
	if err := g.Ensure(ctx, "op-3", first); !errors.Is(err, ErrStaleGeneration) {
		t.Fatalf("stale: %v", err)
	}
	if err := g.Ensure(ctx, "op-1", second); !errors.Is(err, ErrMutationIDReuse) {
		t.Fatalf("mutation reuse: %v", err)
	}
	got, err := g.Observe(ctx, "p")
	if err != nil || got == nil || *got != second {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestRejectsGenerationGapAndOwnerChange(t *testing.T) {
	ctx := context.Background()
	g, err := Open(filepath.Join(t.TempDir(), "gate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	profile := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 2}
	if err := g.Ensure(ctx, "op-1", profile); !errors.Is(err, ErrStaleGeneration) {
		t.Fatalf("gap: %v", err)
	}
	profile.Version = 1
	if err := g.Ensure(ctx, "op-1", profile); err != nil {
		t.Fatal(err)
	}
	profile.Version = 2
	profile.OwnerID = "c"
	if err := g.Ensure(ctx, "op-2", profile); !errors.Is(err, ErrStaleGeneration) {
		t.Fatalf("owner: %v", err)
	}
}

func TestConcurrentDuplicateMutation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gate.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	profile := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	errs := make(chan error, 2)
	for _, gate := range []*Gate{first, second} {
		go func(g *Gate) { errs <- g.Ensure(ctx, "op", profile) }(gate)
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := first.db.QueryRow("SELECT count(*) FROM mutations").Scan(&count); err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}
