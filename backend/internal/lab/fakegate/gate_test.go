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

func TestRotationIsAtomicAndLocal(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gate.db")
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	g, e := Open(path)
	check(e)
	token := func() string {
		t.Helper()
		var secret []byte
		check(g.db.QueryRow("SELECT token FROM synthetic_credentials WHERE profile_id='p'").Scan(&secret))
		if len(secret) != 32 {
			t.Fatal("missing synthetic token")
		}
		return string(secret)
	}
	p := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	check(g.Ensure(ctx, "create", p))
	initial := token()
	p.Version, p.RotatedAt = 2, 2
	_, e = g.db.Exec("CREATE TRIGGER fail_rotation BEFORE INSERT ON mutations BEGIN SELECT RAISE(ABORT,'rollback'); END")
	check(e)
	if g.Ensure(ctx, "rotate", p) == nil || token() != initial {
		t.Fatal("rotation did not roll back")
	}
	_, e = g.db.Exec("DROP TRIGGER fail_rotation")
	check(e)
	check(g.Ensure(ctx, "rotate", p))
	rotated := token()
	if rotated == initial {
		t.Fatal("token unchanged")
	}
	check(g.Close())
	g, e = Open(path)
	check(e)
	defer g.Close()
	check(g.Ensure(ctx, "rotate", p))
	if token() != rotated {
		t.Fatal("duplicate rotation")
	}
	p.Version++
	p.Blocked = true
	check(g.Ensure(ctx, "block", p))
	if token() != rotated {
		t.Fatal("block changed token")
	}
	p.Version++
	p.Blocked = false
	p.RotatedAt = 4
	if !errors.Is(g.Ensure(ctx, "blocked-rotate", p), ErrStaleGeneration) {
		t.Fatal("rotated blocked credential")
	}
	p.RotatedAt = 2
	p.Revoked = true
	check(g.Ensure(ctx, "delete", p))
	var n int
	check(g.db.QueryRow("SELECT count(*) FROM synthetic_credentials").Scan(&n))
	if n != 0 {
		t.Fatal("retained revoked token")
	}
}
