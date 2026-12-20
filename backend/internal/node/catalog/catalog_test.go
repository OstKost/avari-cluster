package catalog

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestCatalog(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "catalog.db")
	open := func() *Catalog {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { db.Close() })
		c, err := Open(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := open()
	input := Import{Source: "keys", LegacyID: "7", Name: "Ana"}
	u, err := c.Import(ctx, input)
	if err != nil || u.ID == "" || u.Version != 1 {
		t.Fatal(u, err)
	}
	results := make(chan error, 2)
	for _, name := range []string{"N", "M"} {
		go func() { _, err := c.Rename(ctx, name, u.ID, 1, name); results <- err }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil || !errors.Is(b, ErrConflict) {
		t.Fatal(a, b)
	}
	if err := c.db.Close(); err != nil {
		t.Fatal(err)
	}
	c = open()
	v, err := c.Import(ctx, input)
	if err != nil || v.ID != u.ID || v.Version != 2 || v.Name == input.Name {
		t.Fatal(v, err)
	}
	replay, err := c.Rename(ctx, v.Name, u.ID, 1, v.Name)
	if err != nil || replay != v {
		t.Fatal(replay, err)
	}
	if _, err = c.Rename(ctx, v.Name, u.ID, 2, "changed"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	input.Name = "Other"
	if _, err = c.Import(ctx, input); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	input.Source = "another"
	other, err := c.Import(ctx, input)
	if err != nil || other.ID == u.ID {
		t.Fatal(other, err)
	}
}
