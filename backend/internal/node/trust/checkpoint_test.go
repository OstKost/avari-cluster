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
	disabled, e := NewFreshness(node, "a", 0, clock)
	check(e)
	oldData, e := issuer.CheckpointPayload(ctx, "a", disabled.Challenge(), now, time.Minute)
	check(e)
	if e := disabled.Accept(ctx, sign(t, root, CheckpointType, oldData)); !errors.Is(e, ErrStale) {
		t.Fatalf("disabled maxAge must refuse proof: %v", e)
	}
}
