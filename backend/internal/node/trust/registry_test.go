package trust

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

func TestSignedRegistryLifecycleAndRestart(t *testing.T) {
	ctx := context.Background()
	rootPub, rootPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subjectPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	grant := sign(t, rootPriv, "avari-grant-v2", []any{"avari-grant-v2", "cluster-a", "grant-1", []byte(subjectPub), "node-b", "p", "create", now.Unix() - 10, now.Unix() + 60, "desktop-admin"})
	issue := sign(t, rootPriv, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(1), "issue", grant})
	revoke := sign(t, rootPriv, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(2), "revoke", grant})
	path := filepath.Join(t.TempDir(), "trust.db")
	reg, err := OpenRegistry(path, "cluster-a", rootPub)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.ApplySigned(ctx, revoke); !errors.Is(err, ErrMissingGrantEvent) {
		t.Fatalf("out of order=%v", err)
	}
	if err := reg.ApplySigned(ctx, issue); err != nil {
		t.Fatal(err)
	}
	if err := reg.ApplySigned(ctx, issue); err != nil {
		t.Fatal(err)
	}
	active, err := reg.GrantActive(ctx, "cluster-a", "grant-1", grant)
	if err != nil || !active {
		t.Fatalf("active=%v err=%v", active, err)
	}
	if err := reg.Close(); err != nil {
		t.Fatal(err)
	}
	reg, err = OpenRegistry(path, "cluster-a", rootPub)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	if err := reg.ApplySigned(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	if err := reg.ApplySigned(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	active, err = reg.GrantActive(ctx, "cluster-a", "grant-1", grant)
	if err != nil || active {
		t.Fatalf("revoked active=%v err=%v", active, err)
	}
	if err := reg.ApplySigned(ctx, issue); err != nil {
		t.Fatal(err)
	}
	active, err = reg.GrantActive(ctx, "cluster-a", "grant-1", grant)
	if err != nil || active {
		t.Fatalf("old issue resurrected grant: %v %v", active, err)
	}
}

func TestRegistryRejectsUntrustedOrMismatchedChanges(t *testing.T) {
	ctx := context.Background()
	rootPub, rootPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subject, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "trust.db")
	reg, err := OpenRegistry(path, "cluster-a", rootPub)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	grant := sign(t, rootPriv, "avari-grant-v1", []any{"avari-grant-v1", "cluster-a", "grant-1", []byte(subject), "node-b", "p", "create", int64(1), int64(100)})
	bad := sign(t, otherPriv, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(1), "issue", grant})
	if err := reg.ApplySigned(ctx, bad); err == nil {
		t.Fatal("untrusted event accepted")
	}
	wrong := sign(t, rootPriv, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "other", uint64(1), "issue", grant})
	if err := reg.ApplySigned(ctx, wrong); err == nil {
		t.Fatal("mismatched grant accepted")
	}
	if active, err := reg.GrantActive(ctx, "cluster-a", "grant-1", grant); err != nil || active {
		t.Fatalf("unknown active=%v err=%v", active, err)
	}
	otherPub := otherPriv.Public().(ed25519.PublicKey)
	if reopened, err := OpenRegistry(path, "cluster-a", otherPub); err == nil {
		reopened.Close()
		t.Fatal("different authority accepted")
	}
	if reopened, err := OpenRegistry(path, "cluster-b", rootPub); err == nil {
		reopened.Close()
		t.Fatal("different cluster accepted")
	}
}

func TestSignedRegistryRevocationStopsPendingOwnerDecision(t *testing.T) {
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
	grant := sign(t, rootPriv, "avari-grant-v2", []any{"avari-grant-v2", "cluster-a", "grant-1", []byte(subjectPub), "node-b", "p", "create", now.Unix() - 10, now.Unix() + 60, "desktop-admin"})
	issue := sign(t, rootPriv, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(1), "issue", grant})
	revoke := sign(t, rootPriv, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(2), "revoke", grant})
	command := sign(t, subjectPriv, "avari-command-v1", []any{"avari-command-v1", "cluster-a", "grant-1", "op", "p", "node-b", "awg", uint64(0), "create"})
	envelope, err := json.Marshal([]string{grant, command})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	trustPath := filepath.Join(dir, "trust.db")
	nodePath := filepath.Join(dir, "node.db")
	reg, err := OpenRegistry(trustPath, "cluster-a", rootPub)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.ApplySigned(ctx, issue); err != nil {
		t.Fatal(err)
	}
	verifier, err := New("cluster-a", rootPub, reg, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(nodePath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err := commands.New("node-b", store, verifier)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	if _, err := service.Submit(ctx, cmd, envelope); err != nil {
		t.Fatal(err)
	}
	if err := reg.ApplySigned(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	if err := reg.Close(); err != nil {
		t.Fatal(err)
	}
	reg, err = OpenRegistry(trustPath, "cluster-a", rootPub)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	verifier, err = New("cluster-a", rootPub, reg, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	service, err = commands.New("node-b", store, verifier)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Decide(ctx, "op"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revocation ignored: %v", err)
	}
	op, err := store.Get(ctx, "op")
	if err != nil || op.Status != storage.AcceptedLocally {
		t.Fatalf("operation=%+v err=%v", op, err)
	}
}

func TestIssuerMissingSubjectReservations(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "issuer.db")
	if err := InitMembershipIssuer(path, "lab", pub); err != nil {
		t.Fatal(err)
	}
	for _, withGrant := range []bool{false, true} {
		r, err := OpenMembershipIssuer(path, "lab", pub)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.db.Exec("DROP TABLE issuer_subjects"); err != nil {
			t.Fatal(err)
		}
		if withGrant {
			if _, err := r.db.Exec("INSERT INTO grants VALUES ('g','synthetic',1)"); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if r, err := OpenMembershipIssuer(path, "lab", pub); err == nil {
		r.Close()
		t.Fatal("issuer silently lost reserved subject keys")
	}
}

func TestOnlyVerifiedExplicitRevocationIsTerminal(t *testing.T) {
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
	_, other, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	dir := t.TempDir()
	reg, e := OpenRegistry(filepath.Join(dir, "trust.db"), "lab", pub)
	check(e)
	defer reg.Close()
	db, e := storage.Open(filepath.Join(dir, "node.db"))
	check(e)
	defer db.Close()
	now := time.Unix(100, 0)
	gate, e := NewFreshness(reg, "b", time.Minute, func() time.Time { return now })
	check(e)
	v, e := New("lab", pub, gate, func() time.Time { return now })
	check(e)
	svc, e := commands.New("b", db, v)
	check(e)
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Kind: profiles.Create, Protocol: "awg"}
	grant := sign(t, root, "avari-grant-v2", []any{"avari-grant-v2", "lab", "g", subject, "b", "p", "critical:create", 1, 200, "desktop-admin"})
	issue := sign(t, root, "avari-grant-event-v1", []any{"avari-grant-event-v1", "lab", "g", 1, "issue", grant})
	revoke := sign(t, root, "avari-grant-event-v1", []any{"avari-grant-event-v1", "lab", "g", 2, "revoke", grant})
	envelope := func(g string, key ed25519.PrivateKey) []byte {
		sig := sign(t, key, "avari-command-v1", []any{"avari-command-v1", "lab", "g", "op", "p", "b", "awg", 0, "create"})
		raw, e := json.Marshal([]string{g, sig})
		check(e)
		return raw
	}
	retryable := func(raw []byte) {
		t.Helper()
		err := v.Verify(ctx, cmd, raw)
		if err == nil || errors.Is(err, profiles.ErrGrantRevoked) {
			t.Fatalf("incorrect classification %v", err)
		}
		if _, e := db.Get(ctx, "op"); !errors.Is(e, storage.ErrNotFound) {
			t.Fatalf("unexpected operation %v", e)
		}
	}
	valid := envelope(grant, actor)
	retryable(valid)
	check(reg.ApplySigned(ctx, issue))
	retryable(valid)
	now = time.Unix(201, 0)
	retryable(valid)
	check(reg.ApplySigned(ctx, revoke))
	retryable(envelope(grant, other))
	different := sign(t, root, "avari-grant-v2", []any{"avari-grant-v2", "lab", "g", subject, "b", "p", "critical:create", 1, 300, "desktop-admin"})
	retryable(envelope(different, actor))
	if _, e := svc.Submit(ctx, cmd, valid); !errors.Is(e, commands.ErrAuthorization) {
		t.Fatal(e)
	}
	if _, e := db.Get(ctx, "op"); !errors.Is(e, storage.ErrNotFound) {
		t.Fatal("direct denial created an operation")
	}
	if err := v.Verify(ctx, cmd, valid); !errors.Is(err, profiles.ErrGrantRevoked) || !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	if !reg.ConfirmRevoked(ctx, cmd, valid) {
		t.Fatal("missing proof")
	}
	foreign := cmd
	foreign.ProfileID = "other"
	if reg.ConfirmRevoked(ctx, foreign, valid) {
		t.Fatal("wrong scope")
	}
	check(reg.Close())
	retryable(valid)
}
