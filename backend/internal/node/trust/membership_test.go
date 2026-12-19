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
