package trust

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"path/filepath"
	"testing"
)

func TestSignedEventsSyncAcrossTwoRegistries(t *testing.T) {
	ctx := context.Background()
	root, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subject, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	grant := sign(t, private, "avari-grant-v1", []any{"avari-grant-v1", "cluster-a", "grant-1", []byte(subject), "b", "p", "create", int64(1), int64(100)})
	issue := sign(t, private, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(1), "issue", grant})
	revoke := sign(t, private, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(2), "revoke", grant})
	dir := t.TempDir()
	source, err := OpenRegistry(filepath.Join(dir, "a.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	path := filepath.Join(dir, "b.db")
	target, err := OpenRegistry(path, "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.ApplySigned(ctx, issue); err != nil {
		t.Fatal(err)
	}
	if err := source.ApplySigned(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	cursor, err := SyncEvents(ctx, source, target, 0, 1)
	if err != nil || cursor == 0 {
		t.Fatalf("first page %d: %v", cursor, err)
	}
	active, err := target.GrantActive(ctx, "cluster-a", "grant-1", grant)
	if err != nil || !active {
		t.Fatalf("first page active=%v err=%v", active, err)
	}
	if err := target.Close(); err != nil {
		t.Fatal(err)
	}
	target, err = OpenRegistry(path, "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	// Restarting a scan from zero safely redelivers the already persisted event.
	cursor, err = SyncEvents(ctx, source, target, 0, 1)
	if err != nil || cursor == 0 {
		t.Fatalf("replay %d: %v", cursor, err)
	}
	cursor, err = SyncEvents(ctx, source, target, cursor, 1)
	if err != nil || cursor == 0 {
		t.Fatalf("revoke %d: %v", cursor, err)
	}
	active, err = target.GrantActive(ctx, "cluster-a", "grant-1", grant)
	if err != nil || active {
		t.Fatalf("revocation active=%v err=%v", active, err)
	}
	cursor, err = SyncEvents(ctx, source, target, cursor, 1)
	if err != nil || cursor != 0 {
		t.Fatalf("end %d: %v", cursor, err)
	}
}

type fakeEventSource struct{ events []SignedEvent }

func (f fakeEventSource) ListSignedEvents(context.Context, int64, int) ([]SignedEvent, error) {
	return f.events, nil
}

func TestSyncDoesNotSkipInvalidEvent(t *testing.T) {
	ctx := context.Background()
	root, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	target, err := OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	cursor, err := SyncEvents(ctx, fakeEventSource{events: []SignedEvent{{Cursor: 1, Envelope: "invalid"}}}, target, 0, 10)
	if err == nil || cursor != 0 {
		t.Fatalf("cursor=%d err=%v", cursor, err)
	}
}

func TestSyncReturnsLastAppliedCursorOnFailure(t *testing.T) {
	ctx := context.Background()
	root, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subject, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	grant := sign(t, private, "avari-grant-v1", []any{"avari-grant-v1", "cluster-a", "grant-1", []byte(subject), "b", "p", "create", int64(1), int64(100)})
	issue := sign(t, private, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(1), "issue", grant})
	target, err := OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	source := fakeEventSource{events: []SignedEvent{{Cursor: 1, Envelope: issue}, {Cursor: 2, Envelope: "invalid"}}}
	cursor, err := SyncEvents(ctx, source, target, 0, 10)
	if err == nil || cursor != 1 {
		t.Fatalf("cursor=%d err=%v", cursor, err)
	}
	active, err := target.GrantActive(ctx, "cluster-a", "grant-1", grant)
	if err != nil || !active {
		t.Fatalf("first event missing: active=%v err=%v", active, err)
	}
}

func TestMembershipEventsReplicateAndRevoke(t *testing.T) {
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
	revoke := sign(t, private, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", "node-b", uint64(2), "revoke", spki, []byte(key)})
	dir := t.TempDir()
	source, err := OpenRegistry(filepath.Join(dir, "a.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	target, err := OpenRegistry(filepath.Join(dir, "b.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if err := source.ApplyMembership(ctx, issue); err != nil {
		t.Fatal(err)
	}
	cursor, err := SyncEvents(ctx, source, target, 0, 10)
	if err != nil || cursor == 0 {
		t.Fatalf("issue cursor=%d err=%v", cursor, err)
	}
	if _, err := target.ResolveOwner(ctx, "node-b"); err != nil {
		t.Fatal(err)
	}
	if err := source.ApplyMembership(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncEvents(ctx, source, target, cursor, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := target.ResolveOwner(ctx, "node-b"); err == nil {
		t.Fatal("revoked membership accepted")
	}
}
