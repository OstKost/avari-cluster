package trust

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestCheckpointCriticalGrant(t *testing.T) {
	ctx := context.Background()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	pub, root, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	subject, actor, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	open := func(path string) *SignedRegistry {
		reg, e := OpenRegistry(path, "lab", pub)
		check(e)
		t.Cleanup(func() { reg.Close() })
		return reg
	}
	issuer := open(filepath.Join(t.TempDir(), "authority.db"))
	path := filepath.Join(t.TempDir(), "node.db")
	node := open(path)
	const pilotMaxAge = 5 * time.Minute
	now := time.Unix(1000, 0)
	clock := func() time.Time { return now }
	gate, e := NewFreshness(node, "a", pilotMaxAge, clock)
	check(e)
	makeEvent := func(id, kind string) (string, string) {
		grant := sign(t, root, "avari-grant-v2", []any{"avari-grant-v2", "lab", id, subject, "a", "p", kind, 1, 9999, "desktop-admin"})
		event := sign(t, root, "avari-grant-event-v1", []any{"avari-grant-event-v1", "lab", id, 1, "issue", grant})
		check(issuer.ApplySigned(ctx, event))
		return grant, event
	}
	tlsKey, _, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	spki, e := x509.MarshalPKIXPublicKey(tlsKey)
	check(e)
	result, _, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	enrollment := sign(t, root, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", "a", 1, "enroll", spki, result})
	check(issuer.ApplySigned(ctx, enrollment))
	grant, event := makeEvent("g", "critical:create")
	_, missing := makeEvent("other", "create")
	check(node.ApplySigned(ctx, event))
	check(node.ApplySigned(ctx, enrollment))
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "a", Kind: profiles.Create, Protocol: "awg"}
	signature := sign(t, actor, "avari-command-v1", []any{"avari-command-v1", "lab", "g", "op", "p", "a", "awg", 0, "create"})
	envelope, e := json.Marshal([]string{grant, signature})
	check(e)
	withoutGuard, e := New("lab", pub, node, clock)
	check(e)
	if e := withoutGuard.Verify(ctx, cmd, envelope); !errors.Is(e, ErrUnauthorized) {
		t.Fatalf("critical scope without freshness: %v", e)
	}
	for _, failure := range []error{context.Canceled, context.DeadlineExceeded, ErrStale, errors.New("storage unavailable")} {
		v, err := New("lab", pub, criticalFailure{node, failure}, clock)
		check(err)
		if got := v.Verify(ctx, cmd, envelope); !errors.Is(got, failure) {
			t.Fatalf("expected %v, got %v", failure, got)
		}
	}
	verify := func(allowed bool) {
		t.Helper()
		v, e := New("lab", pub, gate, clock)
		check(e)
		if e := v.Verify(ctx, cmd, envelope); (e == nil) != allowed {
			t.Fatalf("allowed=%v got %v", allowed, e)
		}
	}
	proof := func() string {
		data, e := issuer.CheckpointPayload(ctx, "a", gate.Challenge(), now, pilotMaxAge)
		check(e)
		return sign(t, root, CheckpointType, data)
	}
	verify(false)
	old := proof()
	if !errors.Is(gate.Accept(ctx, old), ErrStale) {
		t.Fatal("missing event accepted")
	}
	check(node.ApplySigned(ctx, missing))
	verify(false)
	fresh := proof()
	check(gate.Accept(ctx, fresh))
	verify(true)
	for _, bad := range [][3]string{{"other", "g", grant}, {"lab", "wrong", grant}, {"lab", "g", "other"}} {
		if err := gate.CheckCritical(ctx, bad[0], bad[1], bad[2]); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("invalid grant accepted: %v", err)
		}
	}
	if gate.Accept(ctx, fresh) == nil {
		t.Fatal("replayed challenge")
	}
	now = now.Add(pilotMaxAge - time.Second)
	verify(true)
	now = now.Add(time.Second)
	verify(false)
	check(gate.Accept(ctx, proof()))
	verify(true)
	_, next := makeEvent("new", "create")
	if !errors.Is(gate.Accept(ctx, proof()), ErrStale) {
		t.Fatal("newer authority state ignored")
	}
	verify(false)
	check(node.ApplySigned(ctx, next))
	final := proof()
	check(gate.Accept(ctx, final))
	verify(true)
	check(node.Close())
	node = open(path)
	gate, e = NewFreshness(node, "a", pilotMaxAge, clock)
	check(e)
	if gate.Accept(ctx, final) == nil {
		t.Fatal("pre-restart proof accepted")
	}
	verify(false)
	check(gate.Accept(ctx, proof()))
	verify(true)
	revoke := sign(t, root, "avari-grant-event-v1", []any{"avari-grant-event-v1", "lab", "g", 2, "revoke", grant})
	check(node.ApplySigned(ctx, revoke))
	verify(false)
	check(issuer.ApplySigned(ctx, revoke))
	check(gate.Accept(ctx, proof()))
	verify(false)

	revokeNode := sign(t, root, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", "a", 2, "revoke", spki, result})
	check(issuer.ApplySigned(ctx, revokeNode))
	if _, err := issuer.CheckpointPayload(ctx, "a", gate.Challenge(), now, pilotMaxAge); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked issuer target: %v", err)
	}
	check(node.ApplySigned(ctx, revokeNode))
	if err := gate.RequireFresh(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked node: %v", err)
	}
}

func TestCheckpointInvalidProof(t *testing.T) {
	ctx := context.Background()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	pub, root, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	open := func(path string) *SignedRegistry {
		reg, e := OpenRegistry(path, "lab", pub)
		check(e)
		t.Cleanup(func() { reg.Close() })
		return reg
	}
	issuer := open(filepath.Join(t.TempDir(), "authority.db"))
	node := open(filepath.Join(t.TempDir(), "node.db"))
	for _, id := range []string{"a", "b"} {
		tlsKey, _, e := ed25519.GenerateKey(rand.Reader)
		check(e)
		spki, e := x509.MarshalPKIXPublicKey(tlsKey)
		check(e)
		result, _, e := ed25519.GenerateKey(rand.Reader)
		check(e)
		enrollment := sign(t, root, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", id, 1, "enroll", spki, result})
		check(issuer.ApplySigned(ctx, enrollment))
		check(node.ApplySigned(ctx, enrollment))
	}
	now := time.Unix(1000, 0)
	clock := func() time.Time { return now }
	gate, e := NewFreshness(node, "a", time.Minute, clock)
	check(e)
	proofFor := func(nodeID string, at time.Time, maxAge time.Duration) string {
		t.Helper()
		data, e := issuer.CheckpointPayload(ctx, nodeID, gate.Challenge(), at, maxAge)
		check(e)
		return sign(t, root, CheckpointType, data)
	}

	if gate.Accept(ctx, "not a signed checkpoint") == nil {
		t.Fatal("malformed proof accepted")
	}
	if gate.Accept(ctx, sign(t, root, CheckpointType, []byte("{"))) == nil {
		t.Fatal("malformed checkpoint payload accepted")
	}

	check(gate.Accept(ctx, proofFor("a", now, time.Minute)))
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if gate.RequireFresh(cancelled) == nil {
		t.Fatal("cancelled request succeeded")
	}
	check(gate.RequireFresh(ctx))
	if err := gate.Accept(ctx, proofFor("a", now.Add(time.Second), time.Minute)); !errors.Is(err, ErrStale) {
		t.Fatalf("future: %v", err)
	}
	if err := gate.Accept(ctx, proofFor("a", now, 2*time.Minute)); !errors.Is(err, ErrStale) {
		t.Fatalf("overlong: %v", err)
	}
	wrongNode := proofFor("b", now, time.Minute)
	if gate.Accept(ctx, wrongNode) == nil {
		t.Fatal("proof for wrong node accepted")
	}

	stale := proofFor("a", now, time.Minute)
	now = now.Add(2 * time.Minute)
	if gate.Accept(ctx, stale) == nil {
		t.Fatal("expired proof accepted")
	}

	now = time.Unix(1000, 0)
	// Wall time returned to issuance while delivery was delayed. The
	// monotonic budget must run from challenge creation, not first Accept.
	elapsed := time.Now()
	gate, e = newFreshness(node, "a", time.Second, clock, func() time.Time { return elapsed })
	check(e)
	first := gate.Challenge()
	delayed := proofFor("a", now, time.Second)
	now = now.Add(2 * time.Second)
	elapsed = elapsed.Add(2 * time.Second)
	now = now.Add(-2 * time.Second)
	if err := gate.Accept(ctx, delayed); !errors.Is(err, ErrStale) {
		t.Fatalf("delayed first delivery: %v", err)
	}
	if gate.Challenge() == first {
		t.Fatal("expired challenge not replaced")
	}

	waiting := gate.Challenge()
	elapsed = elapsed.Add(time.Second)
	if waiting == gate.Challenge() {
		t.Fatal("Challenge returned expired nonce")
	}
	partial := proofFor("a", now, time.Second)
	elapsed = elapsed.Add(800 * time.Millisecond)
	check(gate.Accept(ctx, partial))
	check(gate.RequireFresh(ctx))
	elapsed = elapsed.Add(200 * time.Millisecond)
	if err := gate.RequireFresh(ctx); !errors.Is(err, ErrStale) {
		t.Fatalf("challenge lifetime extended: %v", err)
	}

	gate, e = newFreshness(node, "a", time.Minute, clock, func() time.Time { return elapsed })
	check(e)
	check(gate.Accept(ctx, proofFor("a", now, time.Second)))
	elapsed = elapsed.Add(time.Second)
	if err := gate.RequireFresh(ctx); !errors.Is(err, ErrStale) {
		t.Fatalf("short signed TTL extended: %v", err)
	}

	gate, e = newFreshness(node, "a", time.Minute, clock, func() time.Time { return elapsed })
	check(e)
	elapsed = elapsed.Add(3 * time.Second)
	delayed = proofFor("a", now, time.Second)
	elapsed = elapsed.Add(2 * time.Second)
	if err := gate.Accept(ctx, delayed); !errors.Is(err, ErrStale) {
		t.Fatalf("delayed short proof accepted: %v", err)
	}
	elapsed = elapsed.Add(5 * time.Second)
	check(gate.Accept(ctx, proofFor("a", now, time.Second)))
	_ = gate.Challenge()
	check(gate.RequireFresh(ctx))

	disabled, e := NewFreshness(node, "a", 0, clock)
	check(e)
	oldData, e := issuer.CheckpointPayload(ctx, "a", disabled.Challenge(), now, time.Minute)
	check(e)
	if e := disabled.Accept(ctx, sign(t, root, CheckpointType, oldData)); !errors.Is(e, ErrStale) {
		t.Fatalf("disabled maxAge must refuse proof: %v", e)
	}
}

type criticalFailure struct {
	Registry
	err error
}

func (g criticalFailure) CheckCritical(context.Context, string, string, string) error { return g.err }

func TestExportProofRequiresCurrentScopedGrant(t *testing.T) {
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pub, root, err := ed25519.GenerateKey(rand.Reader)
	check(err)
	subject, actor, err := ed25519.GenerateKey(rand.Reader)
	check(err)
	node, err := OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "lab", pub)
	check(err)
	defer node.Close()
	now := time.Unix(100, 0)
	clock := func() time.Time { return now }
	gate, err := NewFreshness(node, "a", time.Minute, clock)
	check(err)
	v, err := New("lab", pub, gate, clock)
	check(err)
	tlsKey, _, err := ed25519.GenerateKey(rand.Reader)
	check(err)
	spki, err := x509.MarshalPKIXPublicKey(tlsKey)
	check(err)
	result, _, err := ed25519.GenerateKey(rand.Reader)
	check(err)
	check(node.ApplySigned(ctx, sign(t, root, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", "a", 1, "enroll", spki, result})))
	grant := sign(t, root, "avari-grant-v2", []any{"avari-grant-v2", "lab", "g", subject, "a", "p", "critical:export", 1, 1000, "desktop-admin"})
	event := func(seq int, kind string) {
		check(node.ApplySigned(ctx, sign(t, root, "avari-grant-event-v1", []any{"avari-grant-event-v1", "lab", "g", seq, kind, grant})))
	}
	event(1, "issue")
	sig := sign(t, actor, "avari-command-v1", []any{"avari-command-v1", "lab", "g", "nonce", "p", "a", "", 1, "export"})
	proof, err := json.Marshal([]string{grant, sig})
	check(err)
	verify := func() error { return v.VerifyExport(ctx, "a", "p", "nonce", 1, proof) }
	refresh := func() {
		data, err := node.CheckpointPayload(ctx, "a", gate.Challenge(), now, time.Minute)
		check(err)
		check(gate.Accept(ctx, sign(t, root, CheckpointType, data)))
	}
	if verify() == nil {
		t.Fatal("missing checkpoint")
	}
	refresh()
	check(verify())
	if v.VerifyExport(ctx, "a", "p", "other", 1, proof) == nil || v.VerifyExport(ctx, "a", "p", "nonce", 2, proof) == nil || v.VerifyExport(ctx, "b", "p", "nonce", 1, proof) == nil || v.VerifyExport(ctx, "a", "other", "nonce", 1, proof) == nil {
		t.Fatal("wrong binding")
	}
	if v.Verify(ctx, profiles.Command{OwnerID: "a", ProfileID: "p", Kind: "export", ExpectedVersion: 1, OperationID: "nonce"}, proof) == nil {
		t.Fatal("export accepted as mutation")
	}
	now = now.Add(time.Minute)
	if verify() == nil {
		t.Fatal("stale checkpoint")
	}
	refresh()
	check(verify())
	event(2, "revoke")
	refresh()
	if verify() == nil {
		t.Fatal("revoked export")
	}
}
