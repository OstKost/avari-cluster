package protocols

import "testing"

func TestCanonicalProtocolAliases(t *testing.T) {
	cases := map[string]string{
		"Mieru":      "mieru",
		"mieru":      "mieru",
		"Hysteria 2": "hy2",
		"hysteria2":  "hy2",
		"HY2":        "hy2",
		"AmneziaWG":  "awg",
		"awg":        "awg",
	}
	for input, want := range cases {
		got, ok := Canonical(input)
		if !ok || got != want {
			t.Fatalf("Canonical(%q) = %q,%v want %q,true", input, got, ok, want)
		}
	}
	// VLESS + REALITY is temporarily disabled everywhere (2026-12-23).
	for _, bad := range []string{"", "OpenVPN", "vless\r\n", "unknown", "VLESS + REALITY", "vless+reality", "vless reality", "vless-reality", "reality", "vless"} {
		if got, ok := Canonical(bad); ok {
			t.Fatalf("Canonical(%q) accepted as %q", bad, got)
		}
	}
}
