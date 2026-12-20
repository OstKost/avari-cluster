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

func TestConfirmedMigrationAndTombstone(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "owner.db")
	db, err := Open(path)
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(err)
	defer db.Close()
	decide := func(c profiles.Command) profiles.Profile {
		_, e := db.Accept(ctx, c)
		check(e)
		d, e := db.Decide(ctx, "b", c.OperationID)
		check(e)
		return *d.Profile
	}
	p := decide(profiles.Command{Kind: profiles.Create, OperationID: "create", ProfileID: "p", OwnerID: "b", Protocol: "awg"})
	if _, e := db.Confirmed(ctx, "b", "p"); !errors.Is(e, ErrNotFound) {
		t.Fatal(e)
	}
	check(db.ConfirmRuntime(ctx, "create", p))
	_, err = db.db.Exec("DROP TRIGGER publish_confirmation; DROP TABLE confirmed_feed; DROP TABLE confirmed_remote; DROP TABLE confirmed_progress; PRAGMA user_version=5")
	check(err)
	check(db.Close())
	db, err = Open(path)
	check(err)
	defer db.Close()
	first, err := db.Snapshot(ctx, "b", 0, 1)
	check(err)
	if len(first.Rows) != 1 || first.Rows[0].Profile != p {
		t.Fatal(first)
	}
	revoke := decide(profiles.Command{Kind: profiles.Revoke, OperationID: "revoke", ProfileID: "p", OwnerID: "b", ExpectedVersion: 1})
	got, err := db.Confirmed(ctx, "b", "p")
	check(err)
	if got != p {
		t.Fatal(got)
	}
	remote := profiles.Snapshot{Owner: "b", Head: 1, Rows: []profiles.SnapshotRow{{Sequence: 1, Profile: revoke}}}
	if err := db.ImportSnapshot(ctx, remote, 1); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatal("import over local owner", err)
	}
	check(db.ConfirmRecovered(ctx, "revoke", revoke))
	page, err := db.Snapshot(ctx, "b", first.Head, 1)
	check(err)
	if len(page.Rows) != 1 || page.Rows[0].Profile != revoke {
		t.Fatal(page)
	}
	if _, err = db.db.Exec("UPDATE runtime_jobs SET status='Pending' WHERE operation_id='create'; UPDATE runtime_jobs SET status='Applied' WHERE operation_id='create'"); err == nil {
		t.Fatal("late creation replaced tombstone")
	}
	got, err = db.Confirmed(ctx, "b", "p")
	check(err)
	if got != revoke {
		t.Fatal(got)
	}
}

func TestMalformedAppliedRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.db.Exec(`DROP TRIGGER publish_confirmation; DROP TABLE confirmed_feed; DROP TABLE confirmed_remote; DROP TABLE confirmed_progress;
	PRAGMA user_version=5;
	INSERT INTO operations VALUES('op','{}','Applied');
	INSERT INTO decisions VALUES('op','{}');
	INSERT INTO runtime_jobs VALUES('op','{"ID":"p","OwnerID":"b","Version":1,"Revoked":true,"Protocol":"awg"}','Applied');`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if migrated, err := Open(path); err == nil {
		migrated.Close()
		t.Fatal("accepted malformed applied profile")
	}
}

func TestLiveFeedAdvancesBetweenPages(t *testing.T) {
	ctx := t.Context()
	db, err := Open(filepath.Join(t.TempDir(), "peer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p := profiles.Profile{ID: "p", OwnerID: "b", Version: 1, Protocol: "awg"}
	apply := func(after, head int64, v profiles.Profile) {
		t.Helper()
		if err := db.ImportSnapshot(ctx, profiles.Snapshot{Owner: "b", After: after, Head: head, Rows: []profiles.SnapshotRow{{Sequence: after + 1, Profile: v}}}, 1); err != nil {
			t.Fatal(err)
		}
	}
	apply(0, 2, p)
	other := p
	other.ID = "other"
	apply(1, 3, other)
	p.Version = 2
	p.Revoked = true
	apply(2, 3, p)
	if got, err := db.Confirmed(ctx, "b", "p"); err != nil || got != p {
		t.Fatal(got, err)
	}
}

func TestSnapshotCompactedRotation(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "rotation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p := profiles.Profile{ID: "a", OwnerID: "b", Protocol: "awg", Version: 1}
	apply := func(after int64) error {
		return db.ImportSnapshot(t.Context(), profiles.Snapshot{Owner: "b", After: after, Head: after + 1, Rows: []profiles.SnapshotRow{{Sequence: after + 1, Profile: p}}}, 1)
	}
	if err = apply(0); err != nil {
		t.Fatal(err)
	}
	p.Version, p.RotatedAt = 4, 4
	if err = apply(1); err != nil {
		t.Fatal(err)
	}
	p.Version, p.Revoked, p.RotatedAt = 5, true, 3
	if apply(2) == nil {
		t.Fatal("accepted credential rollback")
	}
	p.RotatedAt = 4
	if err = apply(2); err != nil {
		t.Fatal(err)
	}
	p.Version, p.Revoked, p.RotatedAt = 6, false, 6
	if apply(3) == nil {
		t.Fatal("rotation resurrected revoked profile")
	}
}
