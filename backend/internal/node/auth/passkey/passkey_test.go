package passkey

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
)

func authDataFor(t *testing.T, rpID string, flags byte, count uint32, credID []byte, cose []byte) []byte {
	t.Helper()
	h := sha256.Sum256([]byte(rpID))
	out := append([]byte(nil), h[:]...)
	out = append(out, flags)
	var c [4]byte
	binary.BigEndian.PutUint32(c[:], count)
	out = append(out, c[:]...)
	if flags&0x40 != 0 {
		out = append(out, make([]byte, 16)...)
		var l [2]byte
		binary.BigEndian.PutUint16(l[:], uint16(len(credID)))
		out = append(out, l[:]...)
		out = append(out, credID...)
		out = append(out, cose...)
	}
	return out
}

func makeClientData(t *testing.T, typ, challenge, origin string) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"type": typ, "challenge": challenge, "origin": origin})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPasskeyRegistrationAndLoginES256(t *testing.T) {
	ctx := context.Background()
	store, err := accounts.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Unix(1_700_000_000, 0)
	if err := store.Create(ctx, accounts.Account{ActorID: "admin-1", Login: "admin", PasswordHash: "x", Role: "web-admin"}); err != nil {
		t.Fatal(err)
	}
	m, err := New(store, "admin.test", []string{"https://admin.test"}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x, y := BigIntPad(key.X), BigIntPad(key.Y)
	cose := TestCOSEPublicKey(AlgES256, x, y)
	credID := make([]byte, 32)
	rand.Read(credID)
	reg, err := m.IssueChallenge("register", "", "admin-1")
	if err != nil {
		t.Fatal(err)
	}
	att := TestAttestationObject(authDataFor(t, "admin.test", 0x01|0x04|0x40, 0, credID, cose))
	cred, err := m.CompleteRegistration(ctx, reg.ID, makeClientData(t, "webauthn.create", reg.Challenge, "https://admin.test"), att)
	if err != nil {
		t.Fatal(err)
	}
	if cred.ActorID != "admin-1" || cred.Alg != AlgES256 {
		t.Fatalf("unexpected credential: %+v", cred)
	}
	// Login challenge and assertion.
	login, err := m.IssueChallenge("login", "admin", "")
	if err != nil {
		t.Fatal(err)
	}
	ad := authDataFor(t, "admin.test", 0x01|0x04, 1, nil, nil)
	cd := makeClientData(t, "webauthn.get", login.Challenge, "https://admin.test")
	cdHash := sha256.Sum256(cd)
	msg := append(append([]byte(nil), ad...), cdHash[:]...)
	sig, err := SignES256(key, msg)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := m.CompleteLogin(ctx, login.ID, AssertionInput{CredentialID: credID, ClientDataJSON: cd, AuthenticatorData: ad, Signature: sig})
	if err != nil || acc.ActorID != "admin-1" {
		t.Fatalf("login failed: %+v %v", acc, err)
	}
	// Counter rollback is rejected.
	login2, _ := m.IssueChallenge("login", "admin", "")
	ad2 := authDataFor(t, "admin.test", 0x01|0x04, 1, nil, nil)
	cd2 := makeClientData(t, "webauthn.get", login2.Challenge, "https://admin.test")
	cdHash2 := sha256.Sum256(cd2)
	sig2, _ := SignES256(key, append(append([]byte(nil), ad2...), cdHash2[:]...))
	if _, err := m.CompleteLogin(ctx, login2.ID, AssertionInput{CredentialID: credID, ClientDataJSON: cd2, AuthenticatorData: ad2, Signature: sig2}); !errors.Is(err, ErrReplay) {
		t.Fatalf("counter rollback accepted: %v", err)
	}
	// Untrusted origin and tampered challenge are rejected.
	bad, _ := m.IssueChallenge("login", "admin", "")
	if _, err := m.CompleteLogin(ctx, bad.ID, AssertionInput{CredentialID: credID, ClientDataJSON: makeClientData(t, "webauthn.get", bad.Challenge, "https://evil.test"), AuthenticatorData: ad2, Signature: sig2}); err == nil {
		t.Fatal("untrusted origin accepted")
	}
}

func TestPasskeyEdDSAAndReplay(t *testing.T) {
	ctx := context.Background()
	store, err := accounts.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Create(ctx, accounts.Account{ActorID: "user-1", Login: "user", PasswordHash: "x", Role: "user"}); err != nil {
		t.Fatal(err)
	}
	m, _ := New(store, "admin.test", []string{"https://admin.test"}, nil)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	cose := TestCOSEPublicKey(AlgEdDSA, pub, nil)
	credID := make([]byte, 32)
	rand.Read(credID)
	reg, _ := m.IssueChallenge("register", "", "user-1")
	if _, err := m.CompleteRegistration(ctx, reg.ID, makeClientData(t, "webauthn.create", reg.Challenge, "https://admin.test"), TestAttestationObject(authDataFor(t, "admin.test", 0x01|0x04|0x40, 0, credID, cose))); err != nil {
		t.Fatal(err)
	}
	login, _ := m.IssueChallenge("login", "user", "")
	ad := authDataFor(t, "admin.test", 0x01|0x04, 0, nil, nil)
	cd := makeClientData(t, "webauthn.get", login.Challenge, "https://admin.test")
	cdHash := sha256.Sum256(cd)
	sig := ed25519.Sign(priv, append(append([]byte(nil), ad...), cdHash[:]...))
	if _, err := m.CompleteLogin(ctx, login.ID, AssertionInput{CredentialID: credID, ClientDataJSON: cd, AuthenticatorData: ad, Signature: sig}); err != nil {
		t.Fatal(err)
	}
	// A consumed challenge cannot be replayed.
	if _, err := m.CompleteLogin(ctx, login.ID, AssertionInput{CredentialID: credID, ClientDataJSON: cd, AuthenticatorData: ad, Signature: sig}); !errors.Is(err, ErrExpired) {
		t.Fatalf("replay accepted: %v", err)
	}
}
