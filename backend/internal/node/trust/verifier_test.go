package trust

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	jose "github.com/go-jose/go-jose/v4"
)

type registry struct {
	allowed bool
	err     error
	grant   string
}

func (r *registry) GrantActive(_ context.Context, cluster, grant, signedGrant string) (bool, error) {
	return r.allowed && cluster == "cluster-a" && grant == "grant-1" && (r.grant == "" || r.grant == signedGrant), r.err
}

func sign(t *testing.T, key ed25519.PrivateKey, typ string, payload any) string {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.Sign(data)
	if err != nil {
		t.Fatal(err)
	}
	compact, err := signed.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return compact
}

func TestVerifySignedCommandAndRevocation(t *testing.T) {
	rootPub, rootPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subjectPub, subjectPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	grant := sign(t, rootPriv, "avari-grant-v2", []any{"avari-grant-v2", "cluster-a", "grant-1", []byte(subjectPub), "node-b", "p", "create", now.Unix() - 10, now.Unix() + 60, "desktop-admin"})
	command := sign(t, subjectPriv, "avari-command-v1", []any{"avari-command-v1", "cluster-a", "grant-1", "op", "p", "node-b", "awg", uint64(0), "create"})
	envelope, _ := json.Marshal([]string{grant, command})
	reg := &registry{allowed: true}
	verifier, err := New("cluster-a", rootPub, reg, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if err := verifier.Verify(context.Background(), cmd, envelope); err != nil {
		t.Fatal(err)
	}
	changed := cmd
	changed.ProfileID = "other"
	if err := verifier.Verify(context.Background(), changed, envelope); err == nil {
		t.Fatal("altered command authorized")
	}
	reg.allowed = false
	if err := verifier.Verify(context.Background(), cmd, envelope); err == nil {
		t.Fatal("revoked grant authorized")
	}
	reg.allowed = true
	reg.err = errors.New("unavailable")
	if err := verifier.Verify(context.Background(), cmd, envelope); err == nil {
		t.Fatal("unavailable trust authorized")
	}
}

func TestVerifyRejectsWrongSignatureScopeTimeAndEncoding(t *testing.T) {
	rootPub, rootPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subjectPub, subjectPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	grantPayload := []any{"avari-grant-v2", "cluster-a", "grant-1", []byte(subjectPub), "node-b", "p", "create", now.Unix() - 10, now.Unix() + 60, "desktop-admin"}
	commandPayload := []any{"avari-command-v1", "cluster-a", "grant-1", "op", "p", "node-b", "awg", uint64(0), "create"}
	makeEnvelope := func(root, subject ed25519.PrivateKey, grant, command []any, grantType, commandType string) []byte {
		g := sign(t, root, grantType, grant)
		c := sign(t, subject, commandType, command)
		result, err := json.Marshal([]string{g, c})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	valid := makeEnvelope(rootPriv, subjectPriv, grantPayload, commandPayload, "avari-grant-v2", "avari-command-v1")
	verifier, err := New("cluster-a", rootPub, &registry{allowed: true}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"wrong authority":     makeEnvelope(otherPriv, subjectPriv, grantPayload, commandPayload, "avari-grant-v2", "avari-command-v1"),
		"wrong initiator":     makeEnvelope(rootPriv, otherPriv, grantPayload, commandPayload, "avari-grant-v2", "avari-command-v1"),
		"wrong grant type":    makeEnvelope(rootPriv, subjectPriv, grantPayload, commandPayload, "avari-command-v1", "avari-command-v1"),
		"wrong command type":  makeEnvelope(rootPriv, subjectPriv, grantPayload, commandPayload, "avari-grant-v2", "avari-grant-v2"),
		"wrong scope":         makeEnvelope(rootPriv, subjectPriv, []any{"avari-grant-v2", "cluster-a", "grant-1", []byte(subjectPub), "other", "p", "create", now.Unix() - 10, now.Unix() + 60, "desktop-admin"}, commandPayload, "avari-grant-v2", "avari-command-v1"),
		"expired":             makeEnvelope(rootPriv, subjectPriv, []any{"avari-grant-v2", "cluster-a", "grant-1", []byte(subjectPub), "node-b", "p", "create", now.Unix() - 10, now.Unix(), "desktop-admin"}, commandPayload, "avari-grant-v2", "avari-command-v1"),
		"not yet valid":       makeEnvelope(rootPriv, subjectPriv, []any{"avari-grant-v2", "cluster-a", "grant-1", []byte(subjectPub), "node-b", "p", "create", now.Unix() + 1, now.Unix() + 60, "desktop-admin"}, commandPayload, "avari-grant-v2", "avari-command-v1"),
		"extra command field": makeEnvelope(rootPriv, subjectPriv, grantPayload, append(append([]any{}, commandPayload...), "extra"), "avari-grant-v2", "avari-command-v1"),
		"bad envelope":        []byte(`{"grant":"x","command":"y"}`),
		"trailing json":       append(append([]byte{}, valid...), []byte(" {}")...),
	}
	for name, envelope := range cases {
		t.Run(name, func(t *testing.T) {
			if err := verifier.Verify(context.Background(), cmd, envelope); err == nil {
				t.Fatal("invalid envelope authorized")
			}
		})
	}
	if err := verifier.Verify(context.Background(), cmd, valid); err != nil {
		t.Fatalf("valid: %v", err)
	}
}

func TestSignedCommandRecheckedAgainstRegistryAfterRestart(t *testing.T) {
	ctx := context.Background()
	rootPub, rootPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subjectPub, subjectPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	grant := sign(t, rootPriv, "avari-grant-v2", []any{"avari-grant-v2", "cluster-a", "grant-1", []byte(subjectPub), "node-b", "p", "create", now.Unix() - 10, now.Unix() + 60, "desktop-admin"})
	command := sign(t, subjectPriv, "avari-command-v1", []any{"avari-command-v1", "cluster-a", "grant-1", "op", "p", "node-b", "awg", uint64(0), "create"})
	envelope, err := json.Marshal([]string{grant, command})
	if err != nil {
		t.Fatal(err)
	}
	reg := &registry{allowed: true, grant: grant}
	verifier, err := New("cluster-a", rootPub, reg, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "node.db")
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	service, err := commands.New("node-b", store, verifier)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Submit(ctx, cmd, envelope); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err = commands.New("node-b", store, verifier)
	if err != nil {
		t.Fatal(err)
	}
	reg.allowed = false
	if _, err := service.Decide(ctx, cmd.OperationID); err == nil {
		t.Fatal("revoked grant accepted after restart")
	}
	op, err := store.Get(ctx, cmd.OperationID)
	if err != nil || op.Status != storage.AcceptedLocally {
		t.Fatalf("op=%+v err=%v", op, err)
	}
	reg.allowed = true
	decision, err := service.Decide(ctx, cmd.OperationID)
	if err != nil || decision.Status != profiles.DecisionAccepted {
		t.Fatalf("decision=%+v err=%v", decision, err)
	}
}

func TestAdmissionAuditBindsVerifiedSubjectHash(t *testing.T) {
	ctx := context.Background()
	rootPub, rootPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subjectPub, subjectPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	grant := sign(t, rootPriv, "avari-grant-v2", []any{"avari-grant-v2", "cluster-a", "grant-1", []byte(subjectPub), "node-b", "p", "create", now.Unix() - 10, now.Unix() + 60, "desktop-admin"})
	issue := sign(t, rootPriv, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(1), "issue", grant})
	revoke := sign(t, rootPriv, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(2), "revoke", grant})
	command := sign(t, subjectPriv, "avari-command-v1", []any{"avari-command-v1", "cluster-a", "grant-1", "op", "p", "node-b", "awg", uint64(0), "create"})
	envelope, err := json.Marshal([]string{grant, command})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	reg, err := OpenRegistry(filepath.Join(dir, "trust.db"), "cluster-a", rootPub)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	if err := reg.ApplySigned(ctx, issue); err != nil {
		t.Fatal(err)
	}
	verifier, err := New("cluster-a", rootPub, reg, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte(subjectPub))
	actor, err := verifier.VerifyActor(ctx, cmd, envelope)
	if err != nil || actor != want {
		t.Fatalf("actor=%x want=%x err=%v", actor, want, err)
	}
	foreign := cmd
	foreign.ProfileID = "other"
	if actor, err := verifier.VerifyActor(ctx, foreign, envelope); err == nil || actor != ([32]byte{}) {
		t.Fatalf("unverified actor=%x err=%v", actor, err)
	}
	store, err := storage.Open(filepath.Join(dir, "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err := commands.New("node-b", store, verifier)
	if err != nil {
		t.Fatal(err)
	}
	if created, err := service.Submit(ctx, cmd, envelope); err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	events, err := store.Audit(ctx, cmd.OperationID, 0, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	if events[0].Stage != "admission" || events[0].Outcome != string(storage.AcceptedLocally) || events[0].Actor != hex.EncodeToString(want[:]) {
		t.Fatalf("admission audit=%+v", events[0])
	}
	if err := reg.ApplySigned(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	if actor, err := verifier.VerifyActor(ctx, cmd, envelope); err == nil || !errors.Is(err, profiles.ErrGrantRevoked) || actor != ([32]byte{}) {
		t.Fatalf("revoked actor=%x err=%v", actor, err)
	}
}
