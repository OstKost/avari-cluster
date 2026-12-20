package vlessruntime

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// syntheticPublicKey returns 32 synthetic bytes encoded as raw URL-safe base64,
// matching the reality public key representation (raw 32-byte X25519 key).
func syntheticPublicKey(seed byte) string {
	key := make([]byte, 32)
	for i := range key {
		key[i] = seed + byte(i)
	}
	return base64.RawURLEncoding.EncodeToString(key)
}

func randomUUIDv4(t *testing.T) string {
	t.Helper()
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("crypto/rand: %v", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func testAddrPort(t *testing.T, s string) netip.AddrPort {
	t.Helper()
	ap, err := netip.ParseAddrPort(s)
	if err != nil {
		t.Fatalf("netip.ParseAddrPort(%q): %v", s, err)
	}
	return ap
}

func validRealityForTest(t *testing.T) Reality {
	t.Helper()
	return Reality{
		Endpoint:  testAddrPort(t, "198.51.100.10:443"),
		SNI:       "synthetic.example.test",
		PublicKey: syntheticPublicKey(1),
		ShortID:   "0123456789abcdef",
	}
}

func TestRealityURIFormat(t *testing.T) {
	credential := "b1c2d3e4-f5a6-4b7c-8d9e-0f1a2b3c4d5e"
	pbk := syntheticPublicKey(1)
	c := Reality{
		Endpoint:  testAddrPort(t, "198.51.100.10:443"),
		SNI:       "synthetic.example.test",
		PublicKey: pbk,
		ShortID:   "0123456789abcdef",
	}

	got, err := c.URI("Synthetic Node #1", credential)
	if err != nil {
		t.Fatalf("URI() error = %v", err)
	}

	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	if parsed.Scheme != "vless" {
		t.Errorf("scheme = %q, want vless", parsed.Scheme)
	}
	if parsed.User.Username() != credential {
		t.Errorf("username = %q, want %q", parsed.User.Username(), credential)
	}
	if _, hasPassword := parsed.User.Password(); hasPassword {
		t.Errorf("unexpected password in userinfo")
	}
	if parsed.Host != "198.51.100.10:443" {
		t.Errorf("host = %q, want 198.51.100.10:443", parsed.Host)
	}
	if parsed.Fragment != "Synthetic Node #1" {
		t.Errorf("fragment = %q, want escaped name round-trip", parsed.Fragment)
	}
	q := parsed.Query()
	for key, wantValue := range map[string]string{
		"security":   "reality",
		"encryption": "none",
		"pbk":        pbk,
		"fp":         "chrome",
		"sni":        "synthetic.example.test",
		"sid":        "0123456789abcdef",
		"flow":       "xtls-rprx-vision",
		"type":       "tcp",
	} {
		if values, ok := q[key]; !ok || len(values) != 1 || values[0] != wantValue {
			t.Errorf("query %q = %v, want [%q]", key, values, wantValue)
		}
	}
	if len(q) != 8 {
		t.Errorf("query key count = %d, want 8 (%v)", len(q), q)
	}
}

func TestRealityURIRandomUUIDv4Credential(t *testing.T) {
	uuidRE := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

	for range 4 {
		credential := randomUUIDv4(t)
		if !uuidRE.MatchString(credential) {
			t.Fatalf("test credential %q is not canonical lowercase UUID v4", credential)
		}
		c := validRealityForTest(t)
		got, err := c.URI("synthetic", credential)
		if err != nil {
			t.Fatalf("URI() error = %v", err)
		}
		if !strings.HasPrefix(got, "vless://"+credential+"@") {
			t.Errorf("URI() = %q, want credential %q in authority", got, credential)
		}
		parsed, err := url.Parse(got)
		if err != nil {
			t.Fatalf("url.Parse() error = %v", err)
		}
		if parsed.User.Username() != credential {
			t.Errorf("username = %q, want %q", parsed.User.Username(), credential)
		}
	}
}

func TestRealityURIIPv6(t *testing.T) {
	credential := "b1c2d3e4-f5a6-4b7c-8d9e-0f1a2b3c4d5e"
	pbk := syntheticPublicKey(2)
	c := Reality{
		Endpoint:  testAddrPort(t, "[2001:db8::1]:443"),
		SNI:       "synthetic.example.test",
		PublicKey: pbk,
		ShortID:   "fedcba9876543210",
	}

	got, err := c.URI("ipv6-node", credential)
	if err != nil {
		t.Fatalf("URI() error = %v", err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	if parsed.Hostname() != "2001:db8::1" || parsed.Port() != "443" {
		t.Errorf("hostname/port = %q/%q, want 2001:db8::1/443", parsed.Hostname(), parsed.Port())
	}
}

func TestRealityURIInvalidConfig(t *testing.T) {
	credential := "b1c2d3e4-f5a6-4b7c-8d9e-0f1a2b3c4d5e"
	valid := validRealityForTest(t)

	tests := []struct {
		name   string
		mutate func(*Reality)
	}{
		{"zero value", func(c *Reality) { *c = Reality{} }},
		{"zero endpoint", func(c *Reality) { c.Endpoint = netip.AddrPort{} }},
		{"zero port", func(c *Reality) { c.Endpoint = testAddrPort(t, "198.51.100.10:0") }},
		{"missing sni", func(c *Reality) { c.SNI = "" }},
		{"sni with whitespace", func(c *Reality) { c.SNI = "synthetic.example.test bad" }},
		{"sni with newline", func(c *Reality) { c.SNI = "synthetic.example.test\n" }},
		{"missing public key", func(c *Reality) { c.PublicKey = "" }},
		{"public key invalid base64", func(c *Reality) { c.PublicKey = "not*base64!" }},
		{"public key too short", func(c *Reality) { c.PublicKey = base64.RawURLEncoding.EncodeToString(make([]byte, 31)) }},
		{"public key too long", func(c *Reality) { c.PublicKey = base64.RawURLEncoding.EncodeToString(make([]byte, 33)) }},
		{"public key padded", func(c *Reality) {
			c.PublicKey = base64.URLEncoding.EncodeToString(make([]byte, 32))
		}},
		{"mapped IPv4 with zone", func(c *Reality) { c.Endpoint = testAddrPort(t, "[::ffff:198.51.100.10%eth0]:443") }},
		{"missing short id", func(c *Reality) { c.ShortID = "" }},
		{"short id too short", func(c *Reality) { c.ShortID = "0123456789abcde" }},
		{"short id too long", func(c *Reality) { c.ShortID = "0123456789abcdef0" }},
		{"short id uppercase", func(c *Reality) { c.ShortID = "0123456789ABCDEF" }},
		{"short id non hex", func(c *Reality) { c.ShortID = "0123456789abcdeg" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := valid
			tt.mutate(&c)
			got, err := c.URI("synthetic", credential)
			if err == nil {
				t.Fatalf("URI() error = nil, want error (got %q)", got)
			}
			if got != "" {
				t.Errorf("URI() = %q, want empty string on error", got)
			}
		})
	}
}

func TestRealityURIInvalidCredential(t *testing.T) {
	c := validRealityForTest(t)
	tests := []struct {
		name       string
		credential string
	}{
		{"empty", ""},
		{"not a uuid", "not-a-uuid"},
		{"missing hyphens", "b1c2d3e4f5a64b7c8d9e0f1a2b3c4d5e"},
		{"too short", "b1c2d3e4-f5a6-4b7c-8d9e-0f1a2b3c4d5"},
		{"non hex", "g1c2d3e4-f5a6-4b7c-8d9e-0f1a2b3c4d5e"},
		{"trailing newline", "b1c2d3e4-f5a6-4b7c-8d9e-0f1a2b3c4d5e\n"},
		{"whitespace", " b1c2d3e4-f5a6-4b7c-8d9e-0f1a2b3c4d5e"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.URI("synthetic", tt.credential)
			if err == nil {
				t.Fatalf("URI() error = nil, want error (got %q)", got)
			}
			if got != "" {
				t.Errorf("URI() = %q, want empty string on error", got)
			}
		})
	}
}

func TestRealityURINoLeaks(t *testing.T) {
	valid := validRealityForTest(t)
	secretCredential := "super-secret-credential-marker-9f8e7d"

	_, err := valid.URI("synthetic", secretCredential)
	if err == nil {
		t.Fatal("URI() with invalid credential returned nil error")
	}
	if strings.Contains(err.Error(), secretCredential) {
		t.Errorf("credential leaked in error: %q", err.Error())
	}

	// Valid credential with broken config must not leak the credential or
	// sensitive config values from the error.
	secretName := "synthetic"
	secretSNI := "secret-sni-marker.example.test"
	secretPublicKey := syntheticPublicKey(3)
	secretShortID := "aabbccddeeff0011"
	broken := Reality{
		Endpoint:  valid.Endpoint,
		SNI:       secretSNI + " bad",
		PublicKey: secretPublicKey,
		ShortID:   secretShortID,
	}
	got, err := broken.URI(secretName, secretCredential)
	if err == nil {
		t.Fatalf("URI() with invalid config returned nil error (got %q)", got)
	}
	if got != "" {
		t.Errorf("URI() = %q, want empty string on error", got)
	}
	for _, sensitive := range []string{secretCredential, secretSNI, secretPublicKey, secretShortID} {
		if strings.Contains(err.Error(), sensitive) {
			t.Errorf("sensitive value %q leaked in error: %q", sensitive, err.Error())
		}
	}
}

func TestRealityURINameEscaping(t *testing.T) {
	c := validRealityForTest(t)
	credential := "b1c2d3e4-f5a6-4b7c-8d9e-0f1a2b3c4d5e"
	names := []string{
		"Synthetic Node",
		"node#1",
		"node&x=1",
		"узел",
	}
	for _, name := range names {
		got, err := c.URI(name, credential)
		if err != nil {
			t.Fatalf("URI(%q) error = %v", name, err)
		}
		// The URI must contain exactly one fragment delimiter before the name,
		// with no raw whitespace or extra '#' inside the fragment.
		fragment := got[strings.Index(got, "#")+1:]
		if strings.ContainsAny(fragment, " \t\r\n#") {
			t.Errorf("URI(%q) fragment is not escaped: %q", name, fragment)
		}
		if strings.Count(got, "#") != 1 {
			t.Errorf("URI(%q) has raw '#' in escaped output: %q", name, got)
		}
		parsed, err := url.Parse(got)
		if err != nil {
			t.Fatalf("url.Parse(%q) error = %v", got, err)
		}
		if parsed.Fragment != name {
			t.Errorf("parsed fragment = %q, want %q", parsed.Fragment, name)
		}
	}
}

func TestInvalidName(t *testing.T) {
	for _, name := range []string{"", "  ", "a\nb", "\xff"} {
		if s, err := validRealityForTest(t).URI(name, "b1c2d3e4-f5a6-4b7c-8d9e-0f1a2b3c4d5e"); err == nil || s != "" {
			t.Fatal("invalid name accepted")
		}
	}
}
