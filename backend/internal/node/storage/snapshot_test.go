package storage

import (
	"context"
	"errors"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"path/filepath"
	"testing"
)

func TestSnapshotAtomicProgress(t *testing.T) {
	ctx := context.Background()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "r.db")
	db, e := Open(path)
	check(e)
	a := profiles.Profile{ID: "a", OwnerID: "b", Version: 2, Protocol: "awg", Revoked: true}
	b := profiles.Profile{ID: "other", OwnerID: "b", Version: 1, Protocol: "awg"}
	first := profiles.Snapshot{Owner: "b", Head: 4, Rows: []profiles.SnapshotRow{{Sequence: 3, Profile: a}}}
	second := profiles.Snapshot{Owner: "b", After: 3, Head: 4, Rows: []profiles.SnapshotRow{{Sequence: 4, Profile: b}}}
	if db.ImportSnapshot(ctx, second, 1) == nil {
		t.Fatal("skipped page")
	}
	check(db.ImportSnapshot(ctx, first, 1))
	check(db.Close())
	db, e = Open(path)
	check(e)
	defer db.Close()
	_, e = db.db.Exec("CREATE TRIGGER fail_cursor BEFORE INSERT ON confirmed_progress BEGIN SELECT RAISE(ABORT,'cursor'); END")
	check(e)
	if db.ImportSnapshot(ctx, second, 1) == nil {
		t.Fatal("expected progress failure")
	}
	if _, e = db.Confirmed(ctx, "b", "other"); !errors.Is(e, ErrNotFound) {
		t.Fatal("partial snapshot")
	}
	n, e := db.SnapshotCursor(ctx, "b")
	check(e)
	if n != 3 {
		t.Fatal(n)
	}
	_, e = db.db.Exec("DROP TRIGGER fail_cursor")
	check(e)
	check(db.ImportSnapshot(ctx, second, 1))
	if db.ImportSnapshot(ctx, first, 1) == nil {
		t.Fatal("rewind")
	}
	a.Version = 3
	a.Revoked = false
	if db.ImportSnapshot(ctx, profiles.Snapshot{Owner: "b", After: 4, Head: 5, Rows: []profiles.SnapshotRow{{Sequence: 5, Profile: a}}}, 1) == nil {
		t.Fatal("resurrection")
	}
	n, e = db.SnapshotCursor(ctx, "b")
	check(e)
	if n != 4 {
		t.Fatal(n)
	}
	v, e := db.Confirmed(ctx, "b", "a")
	check(e)
	if !v.Revoked || v.Version != 2 {
		t.Fatal(v)
	}
}
