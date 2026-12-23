package trust

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	jose "github.com/go-jose/go-jose/v4"
)

type sessionRegistry struct {
	active  map[string]string
	revoked map[string]bool
	fresh   bool
}

func (r *sessionRegistry) GrantActive(_ context.Context, cluster, id, token string) (bool, error) {
	if cluster != "lab" || r.active[id] != token {
		return false, nil
	}
	return !r.revoked[id], nil
}
func (r *sessionRegistry) CheckCritical(_ context.Context, cluster, id, token string) error {
	if !r.fresh {
		return ErrStale
	}
	ok, err := r.GrantActive(context.Background(), cluster, id, token)
	if err != nil || !ok {
		return ErrUnauthorized
	}
	return nil
}

func signTestGrantEvent(t *testing.T, key ed25519.PrivateKey, grantID, action, grant string, version int) string {
	t.Helper()
	payload, _ := json.Marshal([]any{"avari-grant-event-v1", "lab", grantID, version, action, grant})
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType("avari-grant-event-v1")))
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

func TestGrantV3RegistryAndSessionCommand(t *testing.T) {
	ctx := context.Background()
	root, rootPriv, _ := ed25519.GenerateKey(rand.Reader)
	reg, err := OpenRegistry(t.TempDir()+"/trust.db", "lab", root)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	now := time.Unix(1_700_000_000, 0)
	g := GrantV3{Typ: GrantV3Type, Cluster: "lab", GrantID: "g1", ActorID: "admin-1", OwnerID: "node-b", ProfileID: "p1", Action: "create", Role: "admin", NotBefore: now.Add(-time.Minute).Unix(), NotAfter: now.Add(time.Hour).Unix()}
	token, err := SignGrantV3(rootPriv, g)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseGrantV3(token, root, "lab"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseGrantV3(token, root, "other"); err == nil {
		t.Fatal("foreign cluster accepted")
	}
	if err := reg.ApplyGrantEvent(ctx, signTestGrantEvent(t, rootPriv, "g1", "issue", token, 1)); err != nil {
		t.Fatal(err)
	}
	cmd := SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op1", ActorID: "admin-1", GrantID: "g1", Action: "create", OwnerID: "node-b", ProfileID: "p1", ExpectedVersion: 0, PayloadSHA256: "0000000000000000000000000000000000000000000000000000000000000000"}
	if _, err := VerifySessionCommand(ctx, reg, root, "lab", token, cmd, now); err != nil {
		t.Fatal(err)
	}
	// Wrong actor/action/scope are rejected.
	bad := cmd
	bad.ActorID = "admin-2"
	if _, err := VerifySessionCommand(ctx, reg, root, "lab", token, bad, now); err == nil {
		t.Fatal("actor mismatch accepted")
	}
	bad = cmd
	bad.Action = "revoke"
	if _, err := VerifySessionCommand(ctx, reg, root, "lab", token, bad, now); err == nil {
		t.Fatal("action mismatch accepted")
	}
	if _, err := VerifySessionCommand(ctx, reg, root, "lab", token, cmd, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expired grant accepted")
	}
	// Revocation in the shared registry stops new commands.
	if err := reg.ApplyGrantEvent(ctx, signTestGrantEvent(t, rootPriv, "g1", "revoke", token, 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifySessionCommand(ctx, reg, root, "lab", token, cmd, now); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked grant accepted: %v", err)
	}
}

func TestSessionCommandCriticalFreshnessAndVerifierEnvelope(t *testing.T) {
	ctx := context.Background()
	root, rootPriv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Unix(1_700_000_000, 0)
	g := GrantV3{Typ: GrantV3Type, Cluster: "lab", GrantID: "g2", ActorID: "admin-1", OwnerID: "node-b", ProfileID: "p1", Action: "critical:rotate", Role: "admin", NotBefore: now.Add(-time.Minute).Unix(), NotAfter: now.Add(time.Hour).Unix()}
	token, _ := SignGrantV3(rootPriv, g)
	reg := &sessionRegistry{active: map[string]string{"g2": token}, revoked: map[string]bool{}, fresh: false}
	payload := `{}`
	sum := sha256Hex(payload)
	cmd := SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op2", ActorID: "admin-1", GrantID: "g2", Action: "critical:rotate", OwnerID: "node-b", ProfileID: "p1", ExpectedVersion: 1, PayloadSHA256: sum}
	if _, err := VerifySessionCommand(ctx, reg, root, "lab", token, cmd, now); !errors.Is(err, ErrStale) {
		t.Fatalf("stale critical accepted: %v", err)
	}
	reg.fresh = true
	if _, err := VerifySessionCommand(ctx, reg, root, "lab", token, cmd, now); err != nil {
		t.Fatal(err)
	}
	// Full verifier path with a stored session envelope.
	v, err := New("lab", root, reg, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	cmdJSON, _ := json.Marshal(cmd)
	env, _ := json.Marshal([]string{token, string(cmdJSON), payload})
	pc := profilesCommandRotate()
	if err := v.Verify(ctx, pc, env); err != nil {
		t.Fatal(err)
	}
	// Tampered payload digest fails.
	cmd.PayloadSHA256 = sum[:63] + "1"
	cmdJSON, _ = json.Marshal(cmd)
	env, _ = json.Marshal([]string{token, string(cmdJSON), payload})
	if err := v.Verify(ctx, pc, env); err == nil {
		t.Fatal("tampered payload accepted")
	}
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func profilesCommandRotate() profiles.Command {
	return profiles.Command{OperationID: "op2", ProfileID: "p1", OwnerID: "node-b", ExpectedVersion: 1, Kind: profiles.Rotate}
}

func TestLegacyRolesRemainCompatible(t *testing.T) {
	for _, role := range []string{"web-admin", "desktop-admin"} {
		if got := NormalizeRole(role); got != "admin" {
			t.Fatalf("NormalizeRole(%q)=%q", role, got)
		}
		if !GrantRoleAllows(role, "create") || !GrantRoleAllows(role, "critical:rotate") {
			t.Fatalf("legacy role %q lost admin grants", role)
		}
	}
	pub, root, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(100, 0)
	g := GrantV3{Typ: GrantV3Type, Cluster: "lab", GrantID: "g-legacy-role", ActorID: "admin-1", OwnerID: "node-b", ProfileID: "p1", Action: "critical:rotate", Role: "web-admin", NotBefore: now.Add(-time.Minute).Unix(), NotAfter: now.Add(time.Hour).Unix()}
	token, err := SignGrantV3(root, g)
	if err != nil {
		t.Fatalf("sign legacy role grant: %v", err)
	}
	parsed, err := ParseGrantV3(token, pub, "lab")
	if err != nil || parsed.Role != "web-admin" {
		t.Fatalf("parse legacy role grant: %+v %v", parsed, err)
	}
	cmd := SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op-legacy", ActorID: "admin-1", GrantID: "g-legacy-role", Action: "critical:rotate", OwnerID: "node-b", ProfileID: "p1", ExpectedVersion: 1, PayloadSHA256: sha256Hex("{}")}
	reg := &sessionRegistry{active: map[string]string{"g-legacy-role": token}, revoked: map[string]bool{}, fresh: true}
	if _, err := VerifySessionCommand(context.Background(), reg, pub, "lab", token, cmd, now); err != nil {
		t.Fatalf("legacy role session command rejected: %v", err)
	}
}

func TestSessionCommandCreateMetadataVerification(t *testing.T) {
	ctx := context.Background()
	root, rootPriv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Unix(1_700_000_000, 0)
	g := GrantV3{Typ: GrantV3Type, Cluster: "lab", GrantID: "g-meta", ActorID: "admin-1", OwnerID: "node-b", ProfileID: "p-meta", Action: "create", Role: "admin", NotBefore: now.Add(-time.Minute).Unix(), NotAfter: now.Add(time.Hour).Unix()}
	token, err := SignGrantV3(rootPriv, g)
	if err != nil {
		t.Fatal(err)
	}
	payload := `{"protocol":"awg","name":"Laptop","route":"Direct","owner_id":"node-b","user_id":"user-1","profile_id":"p-meta","server_id":"node-b"}`
	sum := sha256.Sum256([]byte(payload))
	sc := SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op-meta", ActorID: "admin-1", GrantID: "g-meta", Action: "create", OwnerID: "node-b", ProfileID: "p-meta", ExpectedVersion: 0, PayloadSHA256: hex.EncodeToString(sum[:])}
	cmd := profiles.Command{OperationID: "op-meta", ProfileID: "p-meta", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create, Name: "Laptop", Route: "Direct", UserID: "user-1", ServerID: "node-b"}
	cmdJSON, _ := json.Marshal(sc)
	env, _ := json.Marshal([]string{token, string(cmdJSON), payload})
	reg := &sessionRegistry{active: map[string]string{"g-meta": token}, revoked: map[string]bool{}, fresh: true}
	v, err := New("lab", root, reg, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Verify(ctx, cmd, env); err != nil {
		t.Fatalf("metadata create rejected: %v", err)
	}
	cmd.Name = "Other"
	if err := v.Verify(ctx, cmd, env); err == nil {
		t.Fatal("tampered metadata accepted")
	}
}

func TestHasActiveGrantAndNodeProjection(t *testing.T) {
	ctx := context.Background()
	root, rootPriv, _ := ed25519.GenerateKey(rand.Reader)
	reg, err := OpenRegistry(t.TempDir()+"/trust.db", "lab", root)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	now := time.Unix(1_700_000_000, 0)
	g := GrantV3{Typ: GrantV3Type, Cluster: "lab", GrantID: "g-read", ActorID: "admin-1", OwnerID: "*", ProfileID: "*", Action: "membership:read", Role: "admin", NotBefore: now.Add(-time.Minute).Unix(), NotAfter: now.Add(time.Hour).Unix()}
	token, err := SignGrantV3(rootPriv, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.ApplyGrantEvent(ctx, signTestGrantEvent(t, rootPriv, "g-read", "issue", token, 1)); err != nil {
		t.Fatal(err)
	}
	if ok, err := reg.HasActiveGrant(ctx, "admin-1", "membership:read", now); err != nil || !ok {
		t.Fatalf("active grant: %v %v", ok, err)
	}
	if ok, err := reg.HasActiveGrant(ctx, "admin-1", "trust:read", now); err != nil || ok {
		t.Fatalf("unexpected action grant: %v %v", ok, err)
	}
	if ok, err := reg.HasActiveGrant(ctx, "admin-1", "membership:read", now.Add(2*time.Hour)); err != nil || ok {
		t.Fatalf("expired grant: %v %v", ok, err)
	}
}
