package catalog

import (
	"crypto/ed25519"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestCatalogLifecycle(t *testing.T) {
	ctx := t.Context()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "users.db")
	open := func() *Catalog {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { db.Close() })
		c, err := openFixture(t, ctx, db, "lab", "a", pub)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := open()
	if err := c.ApplyEpoch(ctx, decision(t, key, "lab", "a", 1)); err != nil {
		t.Fatal(err)
	}
	first, err := c.Create(ctx, 1, "create", "Ana")
	if err != nil || uuid.Validate(first.ID) != nil || first.Version != 1 {
		t.Fatal(first, err)
	}
	if _, err := c.Create(ctx, 1, "create", "Other"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := c.Rename(ctx, 1, "create", first.ID, 1, "Other"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := c.Rename(ctx, 1, "edit", first.ID, 1, "Eva"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Delete(ctx, 1, "stale", first.ID, 1); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := c.Delete(ctx, 1, "edit", first.ID, 2); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	// Fail the last write and require both projection and tombstone to roll back.
	if _, err := c.db.Exec("CREATE TRIGGER fail_receipt BEFORE INSERT ON catalog_edits BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Delete(ctx, 1, "remove", first.ID, 2); err == nil {
		t.Fatal("missing receipt accepted")
	}
	if _, err := c.db.Exec("DROP TRIGGER fail_receipt"); err != nil {
		t.Fatal(err)
	}
	deleted, err := c.Delete(ctx, 1, "remove", first.ID, 2)
	if err != nil || deleted.ID != first.ID || deleted.Version != 3 || deleted.Name != "" {
		t.Fatal(deleted, err)
	}
	input := Import{"keys", "create", "Ana"}
	imported, err := c.Import(ctx, 1, input)
	if err != nil || imported.ID == first.ID {
		t.Fatal(imported, err)
	}
	if _, err := c.Delete(ctx, 1, "drop", imported.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := c.db.Close(); err != nil {
		t.Fatal(err)
	}
	c = open()
	if got, err := c.Create(ctx, 1, "create", "Ana"); err != nil || got != first {
		t.Fatal(got, err)
	}
	if got, err := c.Delete(ctx, 1, "remove", first.ID, 2); err != nil || got != deleted {
		t.Fatal(got, err)
	}
	if _, err := c.Rename(ctx, 1, "revive", first.ID, 3, "Eva"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := c.Delete(ctx, 1, "again", first.ID, 3); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := c.Import(ctx, 1, input); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := c.db.Exec("UPDATE catalog_users SET name=?,version=version+1 WHERE id=? AND version=?", "stale", first.ID, 3); err == nil {
		t.Fatal("legacy update revived user")
	}
	if _, err := c.Create(ctx, 2, "new", "Ana"); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
}
