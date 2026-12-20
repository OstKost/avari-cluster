package ownerresult_test

import (
	"context"
	"crypto/ed25519"
	"errors"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/ownerresult"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type rejectionFixture struct {
	*ownerKeys
	cmd      profiles.Command
	envelope []byte
	revoked  bool
	decision profiles.Decision
	imports  int
}

func (f *rejectionFixture) OwnerResult(context.Context, string, string) (profiles.OwnerResult, error) {
	return profiles.OwnerResult{Decision: f.decision}, nil
}
func (f *rejectionFixture) SignedCommand(context.Context, string) (profiles.Command, []byte, error) {
	return f.cmd, f.envelope, nil
}
func (f *rejectionFixture) ConfirmRevoked(context.Context, profiles.Command, []byte) bool {
	return f.revoked
}
func (f *rejectionFixture) ImportDecision(_ context.Context, _, _ string, d profiles.Decision) error {
	if d != f.decision {
		return errors.New("decision changed")
	}
	f.imports++
	return nil
}
func (f *rejectionFixture) ImportRuntimeConfirmation(context.Context, string, string, profiles.Profile) error {
	return errors.New("unexpected runtime confirmation")
}

func TestSignedRejectionBoundToEnvelope(t *testing.T) {
	ctx := t.Context()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &rejectionFixture{ownerKeys: &ownerKeys{id: "b", key: pub, active: true}, cmd: profiles.Command{OwnerID: "b", ProfileID: "p", OperationID: "op", Protocol: "awg", Kind: profiles.Create}, envelope: []byte(`["grant","signature"]`)}
	digest, err := profiles.RejectionDigest(f.cmd, f.envelope)
	if err != nil {
		t.Fatal(err)
	}
	f.decision = profiles.Decision{Status: profiles.DecisionRejected, RejectionDigest: digest}
	p, err := ownerresult.NewPublisher("lab", "b", priv, f)
	if err != nil {
		t.Fatal(err)
	}
	token, err := p.Get(ctx, "op")
	if err != nil {
		t.Fatal(err)
	}
	r, err := ownerresult.NewReceiver("lab", f, f)
	if err != nil {
		t.Fatal(err)
	}
	reject := func(s string) {
		t.Helper()
		if r.Import(ctx, "b", "op", s) == nil || f.imports != 0 {
			t.Fatal("unverified rejection accepted")
		}
	}
	reject(token)
	f.revoked = true
	reject(token + "a")
	for _, raw := range []string{`["other","signature"]`, `["grant","other"]`, `["grant"]`} {
		f.envelope = []byte(raw)
		reject(token)
	}
	f.envelope = []byte(`[ "grant", "signature" ]`)
	f.cmd.Protocol = "other"
	reject(token)
	f.cmd.Protocol = "awg"
	if err := r.Import(ctx, "b", "op", token); err != nil || f.imports != 1 {
		t.Fatal(err)
	}
	f.decision.RejectionDigest = "bad"
	if _, err := p.Get(ctx, "op"); err == nil {
		t.Fatal("malformed digest signed")
	}
}
