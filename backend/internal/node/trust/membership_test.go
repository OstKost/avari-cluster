package trust

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestSignedMembershipBindsTLSAndSigningKeys(t *testing.T) {
	ctx := context.Background()
	root, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tlsKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(&tlsKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	ownerKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issue := sign(t, private, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", "node-b", uint64(1), "enroll", spki, []byte(ownerKey)})
	revoke := sign(t, private, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", "node-b", uint64(2), "revoke", spki, []byte(ownerKey)})
	path := filepath.Join(t.TempDir(), "trust.db")
	reg, err := OpenRegistry(path, "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.ApplyMembership(ctx, revoke); !errors.Is(err, ErrMissingNodeEvent) {
		t.Fatalf("missing predecessor: %v", err)
	}
	if err := reg.ApplyMembership(ctx, issue); err != nil {
		t.Fatal(err)
	}
	if err := reg.ApplyMembership(ctx, issue); err != nil {
		t.Fatal(err)
	}
	id, err := reg.PeerID(ctx, &x509.Certificate{RawSubjectPublicKeyInfo: spki, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)})
	if err != nil || id != "node-b" {
		t.Fatalf("peer=%q err=%v", id, err)
	}
	key, err := reg.ResolveOwner(ctx, "node-b")
	if err != nil || !key.Equal(ownerKey) {
		t.Fatalf("key=%x err=%v", key, err)
	}
	if err := reg.Close(); err != nil {
		t.Fatal(err)
	}
	reg, err = OpenRegistry(path, "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	if err := reg.ApplyMembership(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.PeerID(ctx, &x509.Certificate{RawSubjectPublicKeyInfo: spki, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}); err == nil {
		t.Fatal("revoked peer authorized")
	}
	if _, err := reg.ResolveOwner(ctx, "node-b"); err == nil {
		t.Fatal("revoked signing key authorized")
	}
	if err := reg.ApplyMembership(ctx, issue); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.ResolveOwner(ctx, "node-b"); err == nil {
		t.Fatal("old event restored revoked node")
	}
}

func TestMembershipRejectsUntrustedAndDuplicateTLSKey(t *testing.T) {
	ctx := context.Background()
	root, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tlsKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(&tlsKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	key, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	bad := sign(t, other, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", "node-b", uint64(1), "enroll", spki, []byte(key)})
	if err := reg.ApplyMembership(ctx, bad); err == nil {
		t.Fatal("untrusted event accepted")
	}
	issue := sign(t, private, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", "node-b", uint64(1), "enroll", spki, []byte(key)})
	if err := reg.ApplyMembership(ctx, issue); err != nil {
		t.Fatal(err)
	}
	duplicate := sign(t, private, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", "node-c", uint64(1), "enroll", spki, []byte(key)})
	if err := reg.ApplyMembership(ctx, duplicate); err == nil {
		t.Fatal("duplicate TLS identity accepted")
	}
	if _, err := reg.ResolveOwner(ctx, "node-c"); err == nil {
		t.Fatal("failed registration persisted")
	}
}

func TestVersionTwoMigrationBackfillsSignedHistory(t *testing.T) {
	ctx := context.Background()
	root, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tlsKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(&tlsKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	key, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issue := sign(t, private, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", "node-b", uint64(1), "enroll", spki, []byte(key)})
	path := filepath.Join(t.TempDir(), "trust.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE identity(cluster_id TEXT NOT NULL, root BLOB NOT NULL);
		CREATE TABLE grants(grant_id TEXT PRIMARY KEY NOT NULL,grant_jws TEXT NOT NULL,revoked INTEGER NOT NULL);
		CREATE TABLE grant_events(grant_id TEXT NOT NULL,version INTEGER NOT NULL,event_jws TEXT NOT NULL,PRIMARY KEY(grant_id,version));
		CREATE TABLE nodes(node_id TEXT PRIMARY KEY NOT NULL,tls_spki BLOB UNIQUE NOT NULL,signing_key BLOB UNIQUE NOT NULL,revoked INTEGER NOT NULL);
		CREATE TABLE node_events(node_id TEXT NOT NULL,version INTEGER NOT NULL,event_jws TEXT NOT NULL,PRIMARY KEY(node_id,version));
		PRAGMA user_version=2`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO identity VALUES (?, ?)", "cluster-a", []byte(root)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO nodes VALUES (?, ?, ?, 0)", "node-b", spki, []byte(key)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO node_events VALUES (?, ?, ?)", "node-b", 1, issue); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	source, err := OpenRegistry(path, "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	// A migrated key remains reserved even when presented for the other role.
	oldSigningSPKI, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	reuse := sign(t, private, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", "other", 1, "enroll", oldSigningSPKI, next})
	if err := source.ApplyMembership(ctx, reuse); !errors.Is(err, ErrNodeEventConflict) {
		t.Fatalf("reuse after migration: %v", err)
	}
	target, err := OpenRegistry(filepath.Join(t.TempDir(), "target.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if _, err := SyncEvents(ctx, source, target, 0, 10); err != nil {
		t.Fatal(err)
	}
	got, err := target.ResolveOwner(ctx, "node-b")
	if err != nil || !got.Equal(key) {
		t.Fatalf("got=%x err=%v", got, err)
	}
}

func TestMembershipRotationHistory(t *testing.T) {
	ctx := context.Background()
	root, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	open := func() *SignedRegistry {
		r, e := OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "lab", root)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { r.Close() })
		return r
	}
	a, b := open(), open()
	fresh := func() ed25519.PublicKey {
		k, _, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		return k
	}
	cert := func(k ed25519.PublicKey) *x509.Certificate {
		spki, e := x509.MarshalPKIXPublicKey(k)
		if e != nil {
			t.Fatal(e)
		}
		return &x509.Certificate{RawSubjectPublicKeyInfo: spki, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	}
	first, second, oldKey, newKey := fresh(), fresh(), fresh(), fresh()
	event := func(id string, v int, action string, tlsKey, result ed25519.PublicKey) string {
		return sign(t, priv, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", id, v, action, cert(tlsKey).RawSubjectPublicKeyInfo, result})
	}
	apply := func(token string, want error) {
		t.Helper()
		if e := a.ApplySigned(ctx, token); !errors.Is(e, want) {
			t.Fatalf("got %v want %v", e, want)
		}
	}
	apply(event("n", 1, "enroll", root, oldKey), ErrNodeEventConflict)
	apply(event("n", 1, "enroll", first, root), ErrNodeEventConflict)
	apply(event("n", 1, "enroll", first, oldKey), nil)
	apply(event("n", 3, "rotate", second, newKey), ErrMissingNodeEvent)
	apply(event("n", 2, "rotate", first, newKey), ErrNodeEventConflict)
	apply(event("n", 2, "rotate", second, oldKey), ErrNodeEventConflict)
	rotate := event("n", 2, "rotate", second, newKey)
	apply(rotate, nil)
	apply(rotate, nil)
	if _, e := SyncEvents(ctx, a, b, 0, 10); e != nil {
		t.Fatal(e)
	}
	for _, r := range []*SignedRegistry{a, b} {
		if _, e := r.PeerID(ctx, cert(first)); !errors.Is(e, ErrUnauthorized) {
			t.Fatal("old certificate accepted")
		}
		if id, e := r.PeerID(ctx, cert(second)); id != "n" || e != nil {
			t.Fatal(id, e)
		}
		if k, e := r.ResolveOwner(ctx, "n"); e != nil || !k.Equal(newKey) {
			t.Fatal("wrong owner key")
		}
	}
	apply(event("n", 3, "rotate", first, fresh()), ErrNodeEventConflict)
	apply(event("other", 1, "enroll", oldKey, fresh()), ErrNodeEventConflict)
	apply(event("n", 3, "revoke", first, oldKey), ErrNodeEventConflict)
	apply(event("n", 3, "revoke", second, newKey), nil)
	apply(event("n", 4, "rotate", fresh(), fresh()), ErrNodeEventConflict)
	if _, e := SyncEvents(ctx, a, b, 0, 10); e != nil {
		t.Fatal(e)
	}
	if _, e := b.ResolveOwner(ctx, "n"); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("revocation not replicated")
	}
}

func TestMembershipMigrationV3(t *testing.T) {
	ctx := context.Background()
	root, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := func() ed25519.PublicKey {
		k, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	spki := func(k ed25519.PublicKey) []byte {
		der, err := x509.MarshalPKIXPublicKey(k)
		if err != nil {
			t.Fatal(err)
		}
		return der
	}
	for _, collision := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "v3.db")
		reg, err := OpenRegistry(path, "lab", root)
		if err != nil {
			t.Fatal(err)
		}
		// Reconstruct v3: it allowed a revoked node's signing key to be reused for TLS.
		if _, err := reg.db.Exec("DROP TABLE used_node_keys; PRAGMA user_version=3"); err != nil {
			t.Fatal(err)
		}
		retired := key()
		active := key()
		if collision {
			active = retired
		}
		if _, err := reg.db.Exec("INSERT INTO nodes VALUES ('old',?,?,1),('current',?,?,0)", spki(key()), []byte(retired), spki(active), []byte(key())); err != nil {
			t.Fatal(err)
		}
		if err := reg.Close(); err != nil {
			t.Fatal(err)
		}
		reg, err = OpenRegistry(path, "lab", root)
		if collision {
			if !errors.Is(err, ErrNodeEventConflict) {
				t.Fatalf("expected migration conflict: %v", err)
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var version, tables int
			if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='used_node_keys'").Scan(&tables); err != nil {
				t.Fatal(err)
			}
			if version != 3 || tables != 0 {
				t.Fatalf("partial migration %d %d", version, tables)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		defer reg.Close()
		for _, reserved := range []ed25519.PublicKey{retired, active} {
			event := sign(t, priv, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", "other", 1, "enroll", spki(reserved), key()})
			if err := reg.ApplyMembership(ctx, event); !errors.Is(err, ErrNodeEventConflict) {
				t.Fatalf("migration failed to reserve historical key: %v", err)
			}
		}
	}
}
