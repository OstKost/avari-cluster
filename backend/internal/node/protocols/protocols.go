// Package protocols maps displayed protocol aliases to canonical runtime IDs.
package protocols

import "strings"

// Canonical returns the runtime protocol ID for a display name or alias.
// VLESS + REALITY is temporarily disabled everywhere (owner decision
// 2026-12-23): its aliases are rejected until the protocol is re-enabled.
func Canonical(input string) (string, bool) {
	for _, r := range input {
		if r == '\t' || r == '\n' || r == '\r' || r == 0 {
			return "", false
		}
	}
	normalized := strings.ToLower(strings.TrimSpace(input))
	switch strings.Join(strings.Fields(normalized), " ") {
	case "mieru":
		return "mieru", true
	case "hysteria 2", "hysteria2", "hysteria-2", "hy2":
		return "hy2", true
	case "amneziawg", "amnezia wg", "amnezia-wg", "awg":
		return "awg", true
	}
	return "", false
}
