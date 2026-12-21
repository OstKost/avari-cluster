package catalog

import (
	"crypto/ed25519"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

func TestScopedCatalogReads(t *testing.T) {
	ctx := t.Context()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	c, err := openFixture(t, ctx, db, "test", "a", pub)
	if err != nil {
		t.Fatal(err)
	}
	all := ReadScope{Cluster: "test", Owner: "a", Epoch: 1, All: true}
	if _, err := c.List(ctx, all, "", 1); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	if err := c.ApplyEpoch(ctx, decision(t, key, "test", "a", 1)); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, op := range []string{"a", "b", "c", "d", "e"} {
		u, err := c.Create(ctx, 1, op, op)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, u.ID)
	}
	slices.Sort(ids)
	if _, err := c.Delete(ctx, 1, "delete", ids[2], 1); err != nil {
		t.Fatal(err)
	}
	changed, err := c.Rename(ctx, 1, "rename", ids[3], 1, "Eva")
	if err != nil {
		t.Fatal(err)
	}
	scope := ReadScope{Cluster: "test", Owner: "a", Epoch: 1, IDs: []string{ids[3], ids[2], ids[1], ids[1]}}
	page, err := c.List(ctx, scope, "", 1)
	if err != nil || len(page.Users) != 1 || page.Users[0].ID != ids[1] || page.NextAfter != ids[1] || page.Stale {
		t.Fatal(page, err)
	}
	last, err := c.List(ctx, scope, page.NextAfter, 1)
	if err != nil || len(last.Users) != 1 || last.Users[0] != changed || last.NextAfter != "" {
		t.Fatal(last, err)
	}
	empty, err := c.List(ctx, scope, ids[3], 100)
	if err != nil || empty.Users == nil || len(empty.Users) != 0 || empty.NextAfter != "" {
		t.Fatal(empty, err)
	}
	for _, id := range []string{ids[0], ids[2], ids[4]} {
		if _, err := c.Get(ctx, scope, id); !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
	}
	if _, err := c.Get(ctx, all, ids[2]); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := c.List(ctx, all, "", 101); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := c.List(ctx, all, "invalid", 1); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	for _, bad := range []ReadScope{{}, {Cluster: "other", Owner: "a", Epoch: 1, All: true}, {Cluster: "test", Owner: "a", Epoch: 1}, {Cluster: "test", Owner: "a", Epoch: 1, IDs: []string{"bad"}}} {
		if _, err := c.List(ctx, bad, "", 1); !errors.Is(err, trust.ErrUnauthorized) {
			t.Fatal(err)
		}
	}
	if err := c.ApplyEpoch(ctx, decision(t, key, "test", "b", 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, all, ids[1]); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
	scope.Owner = "b"
	scope.Epoch = 2
	if _, err := c.Get(ctx, scope, ids[3]); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	stalePage, err := c.List(ctx, scope, "", 1)
	if err != nil || stalePage.Owner != "b" || stalePage.Epoch != 2 || !stalePage.Stale || len(stalePage.Users) != 0 {
		t.Fatal(stalePage, err)
	}
	if _, err := c.Get(ctx, scope, strings.Replace(ids[3], "-", "", 1)); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE nodes SET revoked=1 WHERE node_id='b'"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.List(ctx, scope, "", 1); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
}
