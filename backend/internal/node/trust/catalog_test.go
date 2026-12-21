package trust

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"path/filepath"
	"testing"
)

func TestCatalogIssuerMigrationAndCompetingAssignments(t *testing.T) {
	ctx := t.Context()
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "issuer.db")
	if err := InitMembershipIssuer(path, "lab", pub); err != nil {
		t.Fatal(err)
	}
	open := func() *SignedRegistry {
		r, err := OpenMembershipIssuer(path, "lab", pub)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close() })
		return r
	}
	legacy := open()
	if _, err := legacy.db.Exec("DROP TABLE issuer_catalog; ALTER TABLE membership_issuer DROP COLUMN catalog_head"); err != nil {
		t.Fatal(err)
	}
	legacy.Close()
	a, b := open(), open()
	tokens := make([]string, 2)
	for i, node := range []string{"a", "b"} {
		tls, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		spki, err := x509.MarshalPKIXPublicKey(tls)
		if err != nil {
			t.Fatal(err)
		}
		result, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		event := sign(t, private, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", node, 1, "enroll", spki, []byte(result)})
		if err := a.ApplyMembership(ctx, event); err != nil {
			t.Fatal(err)
		}
		tokens[i] = sign(t, private, "avari-catalog-epoch-v1", []any{"avari-catalog-epoch-v1", "lab", node, 1})
	}
	done := make(chan int, 2)
	for i, r := range []*SignedRegistry{a, b} {
		go func() {
			if err := r.RecordCatalogEpoch(ctx, tokens[i], "", false); err != nil {
				done <- -1
				return
			}
			done <- i
		}()
	}
	x, y := <-done, <-done
	if x < 0 {
		x, y = y, x
	}
	if x < 0 || y >= 0 {
		t.Fatal("expected exactly one committed assignment", x, y)
	}
	reopened := open()
	if err := reopened.RecordCatalogEpoch(ctx, tokens[x], "", false); err != nil {
		t.Fatal(err)
	}
	if err := reopened.RecordCatalogEpoch(ctx, tokens[1-x], "", false); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
}
