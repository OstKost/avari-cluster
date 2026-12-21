package catalog

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	jose "github.com/go-jose/go-jose/v4"
)

func decision(t *testing.T, key ed25519.PrivateKey, cluster, node string, epoch int64) string {
	t.Helper()
	const typ = "avari-catalog-epoch-v1"
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(typ))
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal([]any{typ, cluster, node, epoch})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	token, err := msg.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestEpochFence(t *testing.T) {
	ctx := context.Background()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, wrong, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "state.db")
	open := func(node string) *Catalog {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		c, err := openFixture(t, ctx, db, "test", node, pub)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, b := open("a"), open("b")
	in := Import{"keys", "1", "Ana"}
	if _, err := a.Import(ctx, 1, in); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	first := decision(t, key, "test", "a", 1)
	for _, token := range []string{"bad", decision(t, wrong, "test", "a", 1), decision(t, key, "other", "a", 1), decision(t, key, "test", "a", 0)} {
		if err := a.ApplyEpoch(ctx, token); !errors.Is(err, ErrEpoch) {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := a.ApplyEpoch(ctx, first); err != nil {
			t.Fatal(err)
		}
	}
	u, err := a.Import(ctx, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Import(ctx, 1, in); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	if err := b.ApplyEpoch(ctx, decision(t, key, "test", "b", 1)); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	if err := b.ApplyEpoch(ctx, decision(t, key, "test", "b", 2)); err != nil {
		t.Fatal(err)
	}
	if err := open("a").ApplyEpoch(ctx, first); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	for _, attempt := range []struct {
		c *Catalog
		n int64
	}{{a, 1}, {a, 2}, {b, 1}} {
		if _, err := attempt.c.Rename(ctx, attempt.n, "edit", u.ID, 1, "stale"); !errors.Is(err, ErrEpoch) {
			t.Fatal(err)
		}
	}
	if _, err := b.Rename(ctx, 2, "edit", u.ID, 1, "new"); err != nil {
		t.Fatal(err)
	}
	if err := a.ApplyEpoch(ctx, decision(t, key, "test", "a", 3)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Import(ctx, 1, in); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	if v, err := a.Import(ctx, 3, in); err != nil || v.Name != "new" || v.Version != 2 {
		t.Fatal(v, err)
	}
}

func TestTransferInvalidatesOpenWriteSnapshot(t *testing.T) {
	ctx := t.Context()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "wal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(2)
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil || mode != "wal" {
		t.Fatal(mode, err)
	}
	c, err := openFixture(t, ctx, db, "test", "a", pub)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ApplyEpoch(ctx, decision(t, key, "test", "a", 1)); err != nil {
		t.Fatal(err)
	}
	in := Import{"keys", "1", "Ana"}
	if _, err := c.Import(ctx, 1, in); err != nil {
		t.Fatal(err)
	}
	tx, err := c.write(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := c.ApplyEpoch(ctx, decision(t, key, "test", "b", 2)); err != nil {
		t.Fatal(err)
	}
	_, err = tx.ExecContext(ctx, "UPDATE catalog_users SET name='stale'")
	var sqliteErr interface{ Code() int }
	const busySnapshot = 517
	if !errors.As(err, &sqliteErr) || sqliteErr.Code() != busySnapshot {
		t.Fatalf("expected SQLITE_BUSY_SNAPSHOT, got %v", err)
	}
}

func openFixture(t *testing.T, ctx context.Context, db *sql.DB, cluster, node string, pub ed25519.PublicKey) (*Catalog, error) {
	t.Helper()
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS nodes(node_id TEXT PRIMARY KEY,signing_key BLOB,revoked INTEGER); INSERT OR IGNORE INTO nodes VALUES('a',zeroblob(32),0),('b',zeroblob(32),0)"); err != nil {
		t.Fatal(err)
	}
	return openState(ctx, db, cluster, node, pub)
}
