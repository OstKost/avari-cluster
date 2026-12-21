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

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	jose "github.com/go-jose/go-jose/v4"
)

func openProjectionNode(t *testing.T, ctx context.Context, path, cluster, node string, operator ed25519.PublicKey, keys map[string]ed25519.PublicKey) (*Catalog, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS nodes(node_id TEXT PRIMARY KEY,signing_key BLOB,revoked INTEGER)"); err != nil {
		t.Fatal(err)
	}
	for id, pub := range keys {
		if _, err := db.Exec("INSERT OR REPLACE INTO nodes VALUES(?,?,0)", id, []byte(pub)); err != nil {
			t.Fatal(err)
		}
	}
	c, err := openState(ctx, db, cluster, node, operator)
	if err != nil {
		t.Fatal(err)
	}
	return c, db
}

func signProjectionPage(t *testing.T, key ed25519.PrivateKey, payload []byte) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(catalogPageType))
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func decodeProjectionPage(t *testing.T, token string, pub ed25519.PublicKey) CatalogPage {
	t.Helper()
	msg, err := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(msg.Signatures) != 1 {
		t.Fatal(err)
	}
	raw, err := msg.Verify(pub)
	if err != nil {
		t.Fatal(err)
	}
	var data signedCatalogPage
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	return data.Page
}

// pullProjectionPass advances a replica until one pinned scan reaches a terminal page.
func pullProjectionPass(t *testing.T, ctx context.Context, owner, replica *Catalog, ownerKey ed25519.PrivateKey, limit int) (int, []string) {
	t.Helper()
	var tokens []string
	for pages := 1; pages <= 64; pages++ {
		after, head, err := replica.pageCursor(ctx, "a", 1)
		if err != nil {
			t.Fatal(err)
		}
		token, err := owner.PublishPage(ctx, after, head, limit, ownerKey)
		if err != nil {
			t.Fatal(err)
		}
		page := decodeProjectionPage(t, token, ownerKey.Public().(ed25519.PublicKey))
		if err := replica.ImportPage(ctx, token, limit); err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, token)
		if len(page.Rows) < limit {
			return pages, tokens
		}
	}
	t.Fatal("projection scan did not terminate")
	return 0, nil
}

func TestCatalogProjectionReplication(t *testing.T) {
	ctx := t.Context()
	_, root, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, ownerKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, replicaKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, nextKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	operator := root.Public().(ed25519.PublicKey)
	keys := map[string]ed25519.PublicKey{
		"a": ownerKey.Public().(ed25519.PublicKey),
		"b": replicaKey.Public().(ed25519.PublicKey),
		"c": nextKey.Public().(ed25519.PublicKey),
	}
	dir := t.TempDir()
	owner, _ := openProjectionNode(t, ctx, filepath.Join(dir, "owner.db"), "lab", "a", operator, keys)
	replica, _ := openProjectionNode(t, ctx, filepath.Join(dir, "replica.db"), "lab", "b", operator, keys)
	for _, c := range []*Catalog{owner, replica} {
		if err := c.ApplyEpoch(ctx, decision(t, root, "lab", "a", 1)); err != nil {
			t.Fatal(err)
		}
	}
	ana, err := owner.Import(ctx, 1, Import{Source: "keys", LegacyID: "private-legacy-id", Name: "Ana"})
	if err != nil {
		t.Fatal(err)
	}
	boris, err := owner.Create(ctx, 1, "create-boris", "Boris")
	if err != nil {
		t.Fatal(err)
	}
	dora, err := owner.Create(ctx, 1, "create-dora", "Dora")
	if err != nil {
		t.Fatal(err)
	}
	eva, err := owner.Rename(ctx, 1, "rename-ana", ana.ID, 1, "Eva")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Delete(ctx, 1, "delete-boris", boris.ID, 1); err != nil {
		t.Fatal(err)
	}

	scope := ReadScope{Cluster: "lab", Owner: "a", Epoch: 1, All: true}
	before, err := replica.List(ctx, scope, "", 10)
	if err != nil || !before.Stale || len(before.Users) != 0 {
		t.Fatal(before, err)
	}
	owned, err := owner.List(ctx, scope, "", 10)
	if err != nil || owned.Stale || len(owned.Users) != 2 {
		t.Fatal(owned, err)
	}

	pages, firstTokens := pullProjectionPass(t, ctx, owner, replica, ownerKey, 1)
	if pages != 6 {
		t.Fatalf("expected six bounded pages, got %d", pages)
	}
	after, err := replica.List(ctx, scope, "", 10)
	if err != nil || after.Stale || len(after.Users) != 2 {
		t.Fatal(after, err)
	}
	byID := map[string]User{}
	for _, user := range after.Users {
		byID[user.ID] = user
	}
	if byID[eva.ID] != eva || byID[dora.ID] != dora {
		t.Fatal(after.Users)
	}
	if _, ok := byID[boris.ID]; ok {
		t.Fatal("deleted user visible")
	}
	if _, err := replica.Get(ctx, scope, boris.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	detail, err := replica.Get(ctx, scope, eva.ID)
	if err != nil || detail.User != eva || detail.Stale {
		t.Fatal(detail, err)
	}
	if _, err := replica.PublishPage(ctx, 0, 0, 1, replicaKey); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	if _, err := owner.PublishPage(ctx, 0, 0, 1, replicaKey); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}

	// Reject malformed, misbound and wrong-key signed pages.
	raw, err := json.Marshal(signedCatalogPage{Cluster: "lab", Limit: 1, Page: CatalogPage{Owner: "a", Epoch: 1, After: 0, Head: 4, Rows: []CatalogPageRow{{Sequence: 1, ID: dora.ID, Name: "Dora", Version: 1}}}})
	if err != nil {
		t.Fatal(err)
	}
	valid := signProjectionPage(t, ownerKey, raw)
	if err := owner.ImportPage(ctx, valid, 1); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
	for _, token := range []string{valid + "!", string(raw)} {
		if err := replica.ImportPage(ctx, token, 1); !errors.Is(err, trust.ErrUnauthorized) {
			t.Fatal(err)
		}
	}
	if err := replica.ImportPage(ctx, valid, 2); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
	spaced := signProjectionPage(t, ownerKey, append([]byte(" "), raw...))
	if err := replica.ImportPage(ctx, spaced, 1); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
	wrongKey := signProjectionPage(t, replicaKey, raw)
	if err := replica.ImportPage(ctx, wrongKey, 1); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
	foreign, err := json.Marshal(signedCatalogPage{Cluster: "other", Limit: 1, Page: CatalogPage{Owner: "a", Epoch: 1, After: 0, Head: 4, Rows: []CatalogPageRow{{Sequence: 1, ID: dora.ID, Name: "Dora", Version: 1}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := replica.ImportPage(ctx, signProjectionPage(t, ownerKey, foreign), 1); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}

	// A tombstone and later versions cannot be rolled back or resurrected.
	resurrect, err := json.Marshal(signedCatalogPage{Cluster: "lab", Limit: 1, Page: CatalogPage{Owner: "a", Epoch: 1, After: 5, Head: 100, Rows: []CatalogPageRow{{Sequence: 6, ID: boris.ID, Name: "Boris", Version: 3}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := replica.ImportPage(ctx, signProjectionPage(t, ownerKey, resurrect), 1); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	rollback, err := json.Marshal(signedCatalogPage{Cluster: "lab", Limit: 1, Page: CatalogPage{Owner: "a", Epoch: 1, After: 5, Head: 100, Rows: []CatalogPageRow{{Sequence: 6, ID: eva.ID, Name: "Ana", Version: 1}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := replica.ImportPage(ctx, signProjectionPage(t, ownerKey, rollback), 1); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	fork, err := json.Marshal(signedCatalogPage{Cluster: "lab", Limit: 1, Page: CatalogPage{Owner: "a", Epoch: 1, After: 5, Head: 100, Rows: []CatalogPageRow{{Sequence: 6, ID: eva.ID, Name: "Fork", Version: eva.Version}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := replica.ImportPage(ctx, signProjectionPage(t, ownerKey, fork), 1); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}

	// A later confirmed update reaches the replica, and an older pinned page is rejected.
	final, err := owner.Rename(ctx, 1, "rename-eva", eva.ID, eva.Version, "Eva2")
	if err != nil {
		t.Fatal(err)
	}
	pullProjectionPass(t, ctx, owner, replica, ownerKey, 1)
	detail, err = replica.Get(ctx, scope, eva.ID)
	if err != nil || detail.User != final || detail.Stale {
		t.Fatal(detail, err)
	}
	if err := replica.ImportPage(ctx, firstTokens[0], 1); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}

	// A new epoch rejects pages signed for the previous owner and clears freshness.
	if err := replica.ApplyEpoch(ctx, decision(t, root, "lab", "c", 2)); err != nil {
		t.Fatal(err)
	}
	if err := replica.ImportPage(ctx, valid, 1); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
	oldEpoch, err := json.Marshal(signedCatalogPage{Cluster: "lab", Limit: 1, Page: CatalogPage{Owner: "c", Epoch: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err := replica.ImportPage(ctx, signProjectionPage(t, nextKey, oldEpoch), 1); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	newScope := ReadScope{Cluster: "lab", Owner: "c", Epoch: 2, All: true}
	stale, err := replica.List(ctx, newScope, "", 10)
	if err != nil || !stale.Stale || len(stale.Users) != 0 {
		t.Fatal(stale, err)
	}
}

func TestCatalogProjectionUpdateDuringScan(t *testing.T) {
	ctx := t.Context()
	_, root, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, ownerKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, replicaKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	operator := root.Public().(ed25519.PublicKey)
	keys := map[string]ed25519.PublicKey{
		"a": ownerKey.Public().(ed25519.PublicKey),
		"b": replicaKey.Public().(ed25519.PublicKey),
	}
	dir := t.TempDir()
	owner, _ := openProjectionNode(t, ctx, filepath.Join(dir, "owner.db"), "lab", "a", operator, keys)
	replica, _ := openProjectionNode(t, ctx, filepath.Join(dir, "replica.db"), "lab", "b", operator, keys)
	for _, c := range []*Catalog{owner, replica} {
		if err := c.ApplyEpoch(ctx, decision(t, root, "lab", "a", 1)); err != nil {
			t.Fatal(err)
		}
	}
	ana, err := owner.Create(ctx, 1, "create-ana", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Create(ctx, 1, "create-boris", "Boris"); err != nil {
		t.Fatal(err)
	}
	// Read the first page of a scan pinned before the rename is appended.
	after, head, err := replica.pageCursor(ctx, "a", 1)
	if err != nil {
		t.Fatal(err)
	}
	first, err := owner.PublishPage(ctx, after, head, 1, ownerKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := replica.ImportPage(ctx, first, 1); err != nil {
		t.Fatal(err)
	}
	updated, err := owner.Rename(ctx, 1, "rename-ana", ana.ID, 1, "Eva")
	if err != nil {
		t.Fatal(err)
	}
	pages, _ := pullProjectionPass(t, ctx, owner, replica, ownerKey, 1)
	if pages != 2 { // remaining pinned event plus the terminal empty page
		t.Fatalf("unexpected pinned scan pages: %d", pages)
	}
	scope := ReadScope{Cluster: "lab", Owner: "a", Epoch: 1, All: true}
	page, err := replica.List(ctx, scope, "", 10)
	if err != nil || page.Stale {
		t.Fatal(page, err)
	}
	seen := map[string]User{}
	for _, user := range page.Users {
		seen[user.ID] = user
	}
	// The first completed scan represents the old pinned head; the next incremental pass
	// picks up the rename without rescanning from zero.
	if seen[ana.ID] != ana {
		t.Fatal(seen)
	}
	dora, err := owner.Create(ctx, 1, "create-dora", "Dora")
	if err != nil {
		t.Fatal(err)
	}
	after, head, err = replica.pageCursor(ctx, "a", 1)
	if err != nil {
		t.Fatal(err)
	}
	if after != 2 || head != 0 {
		t.Fatalf("expected completed incremental cursor, got %d %d", after, head)
	}
	next, err := owner.PublishPage(ctx, after, head, 1, ownerKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := replica.ImportPage(ctx, next, 1); err != nil {
		t.Fatal(err)
	}
	partial, err := replica.List(ctx, scope, "", 10)
	if err != nil || !partial.Stale {
		t.Fatalf("partial incremental scan reported fresh: %+v %v", partial, err)
	}
	pages, _ = pullProjectionPass(t, ctx, owner, replica, ownerKey, 1)
	if pages != 2 {
		t.Fatalf("unexpected incremental completion pages: %d", pages)
	}
	detail, err := replica.Get(ctx, scope, ana.ID)
	if err != nil || detail.User != updated || detail.Stale {
		t.Fatal(detail, err)
	}
	if got, err := replica.Get(ctx, scope, dora.ID); err != nil || got.User != dora || got.Stale {
		t.Fatal(got, err)
	}
}

func TestCatalogProjectionHandoffRequiresOwnerConfirmation(t *testing.T) {
	ctx := t.Context()
	_, root, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, ownerKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, replicaKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	operator := root.Public().(ed25519.PublicKey)
	keys := map[string]ed25519.PublicKey{
		"a": ownerKey.Public().(ed25519.PublicKey),
		"b": replicaKey.Public().(ed25519.PublicKey),
	}
	dir := t.TempDir()
	owner, _ := openProjectionNode(t, ctx, filepath.Join(dir, "owner.db"), "lab", "a", operator, keys)
	replica, _ := openProjectionNode(t, ctx, filepath.Join(dir, "replica.db"), "lab", "b", operator, keys)
	for _, c := range []*Catalog{owner, replica} {
		if err := c.ApplyEpoch(ctx, decision(t, root, "lab", "a", 1)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := owner.Create(ctx, 1, "create-ana", "Ana"); err != nil {
		t.Fatal(err)
	}
	pullProjectionPass(t, ctx, owner, replica, ownerKey, 1)
	oldScope := ReadScope{Cluster: "lab", Owner: "a", Epoch: 1, All: true}
	if page, err := replica.List(ctx, oldScope, "", 10); err != nil || page.Stale || len(page.Users) != 1 {
		t.Fatal(page, err)
	}
	epoch2 := decision(t, root, "lab", "b", 2)
	if err := replica.ApplyEpoch(ctx, epoch2); err != nil {
		t.Fatal(err)
	}
	newScope := ReadScope{Cluster: "lab", Owner: "b", Epoch: 2, All: true}
	page, err := replica.List(ctx, newScope, "", 10)
	if err != nil || !page.Stale || len(page.Users) != 0 {
		t.Fatalf("unconfirmed owner reported fresh state: %+v %v", page, err)
	}
	if _, err := replica.PublishPage(ctx, 0, 0, 1, replicaKey); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	if err := replica.ConfirmOwner(ctx, decision(t, root, "lab", "a", 1)); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	reconciled, err := replica.Import(ctx, 2, Import{Source: "keys", LegacyID: "reconciled", Name: "Reconciled"})
	if err != nil {
		t.Fatal(err)
	}
	if err := replica.ConfirmOwner(ctx, epoch2); err != nil {
		t.Fatal(err)
	}
	page, err = replica.List(ctx, newScope, "", 10)
	if err != nil || page.Stale || len(page.Users) != 1 || page.Users[0] != reconciled {
		t.Fatal(page, err)
	}
	token, err := replica.PublishPage(ctx, 0, 0, PageLimit, replicaKey)
	if err != nil {
		t.Fatal(err)
	}
	published := decodeProjectionPage(t, token, replicaKey.Public().(ed25519.PublicKey))
	if published.Owner != "b" || published.Epoch != 2 || len(published.Rows) != 1 || published.Rows[0].ID != reconciled.ID {
		t.Fatal(published)
	}
}

func TestCatalogOwnerReadyUpgradeBackfill(t *testing.T) {
	ctx := t.Context()
	_, root, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, ownerKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	operator := root.Public().(ed25519.PublicKey)
	keys := map[string]ed25519.PublicKey{"a": ownerKey.Public().(ed25519.PublicKey)}
	path := filepath.Join(t.TempDir(), "owner.db")
	c, db := openProjectionNode(t, ctx, path, "lab", "a", operator, keys)
	if err := c.ApplyEpoch(ctx, decision(t, root, "lab", "a", 1)); err != nil {
		t.Fatal(err)
	}
	user, err := c.Create(ctx, 1, "create-ana", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM catalog_owner_ready"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, _ := openProjectionNode(t, ctx, path, "lab", "a", operator, keys)
	scope := ReadScope{Cluster: "lab", Owner: "a", Epoch: 1, All: true}
	page, err := upgraded.List(ctx, scope, "", 10)
	if err != nil || page.Stale || len(page.Users) != 1 || page.Users[0] != user {
		t.Fatal(page, err)
	}
	token, err := upgraded.PublishPage(ctx, 0, 0, PageLimit, ownerKey)
	if err != nil {
		t.Fatal(err)
	}
	published := decodeProjectionPage(t, token, ownerKey.Public().(ed25519.PublicKey))
	if published.Owner != "a" || published.Epoch != 1 || len(published.Rows) != 1 || published.Rows[0].ID != user.ID {
		t.Fatal(published)
	}
}
