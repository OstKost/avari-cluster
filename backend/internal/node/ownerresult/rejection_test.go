package ownerresult_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/ownerresult"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

type revokedKeys struct {
	*ownerKeys
	revoked bool
}

func (k revokedKeys) ConfirmRevoked(context.Context, profiles.Command, []byte) bool { return k.revoked }

func TestSignedRejectionBoundToEnvelope(t *testing.T) {
	ctx := context.Background()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	dir := t.TempDir()
	open := func(id string) *storage.Store {
		s, e := storage.Open(filepath.Join(dir, id+".db"))
		check(e)
		t.Cleanup(func() { s.Close() })
		return s
	}
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Kind: profiles.Create, Protocol: "awg"}
	envelope := []byte(`["grant","signature"]`)
	b := open("b")
	check(b.RejectRevoked(ctx, "b", cmd, envelope))
	check(b.RejectRevoked(ctx, "b", cmd, envelope))
	check(b.Close())
	b = open("b")
	publisher, e := ownerresult.NewPublisher("lab", "b", priv, b)
	check(e)
	token, e := publisher.Get(ctx, "op")
	check(e)
	keys := &revokedKeys{&ownerKeys{id: "b", key: pub, active: true}, false}
	a := open("a")
	_, e = a.AcceptSigned(ctx, cmd, envelope)
	check(e)
	receiver, e := ownerresult.NewReceiver("lab", keys, a)
	check(e)
	if e := receiver.Import(ctx, "b", "op", token); e == nil {
		t.Fatal("missing local revocation accepted")
	}
	keys.revoked = true
	if e := receiver.Import(ctx, "b", "op", token+"a"); e == nil {
		t.Fatal("invalid signature accepted")
	}
	for range 2 {
		check(receiver.Import(ctx, "b", "op", token))
	}
	check(a.Close())
	a = open("a")
	op, e := a.Get(ctx, "op")
	check(e)
	if op.Status != storage.Rejected {
		t.Fatal(op.Status)
	}
	pending, e := a.ListPending(ctx, "b", 0, 10)
	check(e)
	waiting, e := a.ListAwaitingResults(ctx, "b", 0, 10)
	check(e)
	if len(pending)+len(waiting) != 0 {
		t.Fatal("terminal command still queued")
	}
	if _, e := a.RuntimeJob(ctx, "op"); !errors.Is(e, storage.ErrNotFound) {
		t.Fatalf("job: %v", e)
	}
	for i, other := range []string{`["other","signature"]`, `["grant","other"]`} {
		c := open([]string{"c", "d"}[i])
		_, e = c.AcceptSigned(ctx, cmd, []byte(other))
		check(e)
		r, e := ownerresult.NewReceiver("lab", keys, c)
		check(e)
		if e := r.Import(ctx, "b", "op", token); e == nil {
			t.Fatal("rejection accepted for different envelope")
		}
	}
	applied := open("applied")
	_, e = applied.AcceptSigned(ctx, cmd, envelope)
	check(e)
	decision, e := applied.Decide(ctx, "b", "op")
	check(e)
	if e := applied.RejectRevoked(ctx, "b", cmd, envelope); e == nil {
		t.Fatal("overwrote applying")
	}
	check(applied.ConfirmRuntime(ctx, "op", *decision.Profile))
	if e := applied.RejectRevoked(ctx, "b", cmd, envelope); e == nil {
		t.Fatal("overwrote applied")
	}
}
