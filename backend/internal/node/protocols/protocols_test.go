package protocols

import "testing"

func TestCanonicalProtocolAliases(t *testing.T) {
	cases := map[string]string{
		"Mieru":           "mieru",
		"mieru":           "mieru",
		"Hysteria 2":      "hy2",
		"hysteria2":       "hy2",
		"HY2":             "hy2",
		"AmneziaWG":       "awg",
		"awg":             "awg",
		"VLESS + REALITY": "vless",
		"vless+reality":   "vless",
		"vless":           "vless",
	}
	for input, want := range cases {
		got, ok := Canonical(input)
		if !ok || got != want {
			t.Fatalf("Canonical(%q) = %q,%v want %q,true", input, got, ok, want)
		}
	}
	for _, bad := range []string{"", "OpenVPN", "vless\r\n", "unknown"} {
		if got, ok := Canonical(bad); ok {
			t.Fatalf("Canonical(%q) accepted as %q", bad, got)
		}
	}
}
