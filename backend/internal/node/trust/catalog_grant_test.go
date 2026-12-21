package trust

import (
	"crypto/ed25519"
	"errors"
	"testing"
)

func TestCatalogGrantDomainSeparation(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	subject, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	profile := sign(t, key, "avari-grant-v2", []any{"avari-grant-v2", "lab", "g", subject, "a", "p", "create", 1, 100, "web-admin"})
	if _, err := parseGrant(profile, pub, false); err != nil {
		t.Fatal(err)
	}
	if _, err := parseCatalogGrant(profile, pub); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	fields := []any{CatalogGrantType, "lab", "g", subject, "a", 1, "", "create", 1, 100, "web-admin"}
	token := sign(t, key, CatalogGrantType, fields)
	if _, err := parseCatalogGrant(token, pub); err != nil {
		t.Fatal(err)
	}
	for _, history := range []bool{false, true} {
		if _, err := parseGrant(token, pub, history); !errors.Is(err, ErrUnauthorized) {
			t.Fatal(err)
		}
	}
	for i, bad := range map[int]any{0: "avari-grant-v2", 1: "", 2: "", 3: nil, 4: "", 5: 0, 6: "p", 7: "critical:create", 8: 100, 9: 1, 10: "tma-user"} {
		invalid := append([]any(nil), fields...)
		invalid[i] = bad
		if _, err := parseCatalogGrant(sign(t, key, CatalogGrantType, invalid), pub); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("field %d: %v", i, err)
		}
	}
}
