package trust

import (
	"crypto/ed25519"
	"path/filepath"
	"testing"
	"time"
)

func TestCatalogReadProof(t *testing.T) {
	ctx := t.Context()
	pub, root, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	subject, actor, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "lab", pub)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	now := int64(10)
	v, err := New("lab", pub, reg, func() time.Time { return time.Unix(now, 0) })
	if err != nil {
		t.Fatal(err)
	}
	const typ = "avari-catalog-read-v1"
	const event = "avari-grant-event-v1"
	const target = "/api/v1/users?limit=1"
	grant := sign(t, root, CatalogGrantType, []any{CatalogGrantType, "lab", "g", subject, "a", 1, "", "list", 10, 20, "desktop-admin"})
	proof := func(k ed25519.PrivateKey) string {
		return sign(t, k, typ, []any{typ, "lab", "b", "g", "nonce", "GET", target})
	}
	valid := proof(actor)
	for _, tc := range [][5]string{{"a", "nonce", target, "", valid}, {"b", "other", target, "", valid}, {"b", "nonce", target + "0", "", valid}, {"b", "nonce", target, "id", valid}, {"b", "nonce", target, "", proof(root)}} {
		if _, err := v.VerifyCatalogRead(tc[0], tc[1], tc[2], tc[3], grant, tc[4]); err == nil {
			t.Fatal("unbound proof")
		}
	}
	permit, err := v.VerifyCatalogRead("b", "nonce", target, "", grant, valid)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want bool) {
		t.Helper()
		tx, err := reg.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err := permit.Check(ctx, tx); (err == nil) != want {
			t.Fatalf("allowed=%t err=%v", want, err)
		}
	}
	check(false)
	if err := reg.ApplySigned(ctx, sign(t, root, event, []any{event, "lab", "g", 1, "issue", grant})); err != nil {
		t.Fatal(err)
	}
	check(true)
	now = 9
	check(false)
	now = 20
	check(false)
	now = 19
	check(true)
	if err := reg.ApplySigned(ctx, sign(t, root, event, []any{event, "lab", "g", 2, "revoke", grant})); err != nil {
		t.Fatal(err)
	}
	check(false)
}
