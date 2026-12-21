package vlessruntime

import (
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/netip"
	"slices"
)

// Config describes one managed Direct inbound. Never log the private key
// or the generated JSON. Pass the latter to Xray exclusively via stdin.
type Config struct {
	Owner          string
	Listen, Target netip.AddrPort
	Reality        Reality
	PrivateKey     *ecdh.PrivateKey
	Routes         []netip.Prefix
}

func (c Config) serverJSON(active map[string]string) ([]byte, error) {
	if !c.Reality.valid() || c.PrivateKey == nil || c.PrivateKey.Curve() != ecdh.X25519() ||
		base64.RawURLEncoding.EncodeToString(c.PrivateKey.PublicKey().Bytes()) != c.Reality.PublicKey ||
		!c.Listen.IsValid() || c.Listen.Port() == 0 || c.Listen.Addr().Zone() != "" || c.Listen.Addr().IsMulticast() ||
		!c.Target.IsValid() || c.Target.Port() == 0 || c.Target.Addr().Zone() != "" || c.Target.Addr().IsMulticast() || c.Target.Addr().IsUnspecified() ||
		c.Target == c.Listen || c.Target == c.Reality.Endpoint || len(c.Routes) == 0 {
		return nil, errProfile
	}
	for _, r := range c.Routes {
		if !r.IsValid() || r.Bits() == 0 || r != r.Masked() || r.Addr().Is4In6() {
			return nil, errProfile
		}
	}
	type object = map[string]any
	clients := make([]object, 0, len(active))
	seen := make(map[string]bool, len(active))
	for _, name := range slices.Sorted(maps.Keys(active)) {
		id := active[name]
		if _, err := c.Reality.URI(name, id); err != nil || seen[id] {
			return nil, errProfile
		}
		seen[id] = true
		clients = append(clients, object{"id": id, "email": profileHandle(name), "flow": "xtls-rprx-vision"})
	}
	inbound := object{
		"tag": "managed", "listen": c.Listen.Addr().String(), "port": c.Listen.Port(), "protocol": "vless",
		"settings": object{"decryption": "none", "clients": clients},
		"streamSettings": object{"network": "tcp", "security": "reality", "realitySettings": object{
			"target": c.Target.String(), "serverNames": []string{c.Reality.SNI},
			"privateKey": base64.RawURLEncoding.EncodeToString(c.PrivateKey.Bytes()), "shortIds": []string{c.Reality.ShortID},
		}},
	}
	// Xray sends unmatched traffic to the first outbound. Never resolve a
	// domain outside the policy or fall back to unrestricted forwarding.
	return json.Marshal(object{
		"log":       object{"loglevel": "none"},
		"inbounds":  []object{inbound},
		"outbounds": []object{{"protocol": "blackhole", "tag": "deny"}, {"protocol": "freedom", "tag": "direct", "settings": object{"firewall": []object{{"action": "allow", "ip": c.Routes}, {"action": "block"}}}}},
		"routing":   object{"domainStrategy": "AsIs", "rules": []object{{"type": "field", "ip": c.Routes, "outboundTag": "direct"}}},
	})
}

// Xray indexes accounts by a lowercased email. Use a stable label that
// preserves case distinctions in profile IDs and is independent of rotation.
func profileHandle(name string) string {
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:])
}
