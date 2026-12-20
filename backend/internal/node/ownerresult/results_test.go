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

type ownerKeys struct {
	id     string
	key    ed25519.PublicKey
	active bool
}

func (k *ownerKeys) ResolveOwner(_ context.Context, id string) (ed25519.PublicKey, error) {
	if !k.active || id != k.id {
		return nil, errors.New("unknown owner")
	}
	return k.key, nil
}

func TestSignedDecisionAndRuntimeConfirmation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	a, err := storage.Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := storage.Open(filepath.Join(dir, "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	if _, err := a.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	decision, err := b.Decide(ctx, "node-b", "op")
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publisher, err := ownerresult.NewPublisher("cluster-a", "node-b", priv, b)
	if err != nil {
		t.Fatal(err)
	}
	keys := &ownerKeys{id: "node-b", key: pub, active: true}
	receiver, err := ownerresult.NewReceiver("cluster-a", keys, a)
	if err != nil {
		t.Fatal(err)
	}
	token, err := publisher.Get(ctx, "op")
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.Import(ctx, "node-b", "op", token); err != nil {
		t.Fatal(err)
	}
	op, err := a.Get(ctx, "op")
	if err != nil || op.Status != storage.Applying {
		t.Fatalf("op=%+v err=%v", op, err)
	}
	if err := b.ConfirmRuntime(ctx, "op", *decision.Profile); err != nil {
		t.Fatal(err)
	}
	token, err = publisher.Get(ctx, "op")
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.Import(ctx, "node-b", "op", token); err != nil {
		t.Fatal(err)
	}
	if err := receiver.Import(ctx, "node-b", "op", token); err != nil {
		t.Fatal(err)
	}
	op, err = a.Get(ctx, "op")
	if err != nil || op.Status != storage.Applied {
		t.Fatalf("op=%+v err=%v", op, err)
	}
	keys.active = false
	if err := receiver.Import(ctx, "node-b", "op", token); err == nil {
		t.Fatal("revoked owner authorized")
	}
}

func TestRejectsWrongSignatureOrContext(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "owner.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Decide(ctx, "b", "op"); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publisher, err := ownerresult.NewPublisher("c", "b", priv, store)
	if err != nil {
		t.Fatal(err)
	}
	token, err := publisher.Get(ctx, "op")
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := ownerresult.NewVerifier("c", &ownerKeys{id: "b", key: other, active: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.Verify(ctx, "b", "op", token); err == nil {
		t.Fatal("wrong key accepted")
	}
	verifier, err = ownerresult.NewVerifier("other", &ownerKeys{id: "b", key: pub, active: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.Verify(ctx, "b", "op", token); err == nil {
		t.Fatal("wrong cluster accepted")
	}
	verifier, err = ownerresult.NewVerifier("c", &ownerKeys{id: "b", key: pub, active: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.Verify(ctx, "b", "other", token); err == nil {
		t.Fatal("wrong operation accepted")
	}
}

func TestSignedRotation(t *testing.T) {
	ctx := context.Background()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	profile := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 3, Revoked: true, RotatedAt: 2}
	f := &rejectionFixture{decision: profiles.Decision{Status: profiles.DecisionAccepted, Profile: &profile}}
	p, err := ownerresult.NewPublisher("c", "b", priv, f)
	if err != nil {
		t.Fatal(err)
	}
	v, err := ownerresult.NewVerifier("c", &ownerKeys{id: "b", key: pub, active: true})
	if err != nil {
		t.Fatal(err)
	}
	token, err := p.Get(ctx, "op")
	if err != nil {
		t.Fatal(err)
	}
	got, err := v.Verify(ctx, "b", "op", token)
	if err != nil || got.Decision.Profile == nil || *got.Decision.Profile != profile {
		t.Fatalf("rotation lost: %+v %v", got, err)
	}
	profile.RotatedAt = 3
	if _, err = p.Get(ctx, "op"); !errors.Is(err, ownerresult.ErrInvalidResult) {
		t.Fatalf("invalid rotation: %v", err)
	}
}
