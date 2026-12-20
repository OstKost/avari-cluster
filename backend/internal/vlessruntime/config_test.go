package vlessruntime

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

func TestServerConfiguration(t *testing.T) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := Config{Listen: netip.MustParseAddrPort("127.0.0.1:443"), Target: netip.MustParseAddrPort("127.0.0.1:8443"), PrivateKey: key, Routes: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, Reality: validRealityForTest(t)}
	c.Reality.PublicKey = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	id := randomUUIDv4(t)
	active := map[string]string{"alpha": id}
	data, err := c.serverJSON(active)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Inbounds []struct {
			Settings struct {
				Clients []struct{ ID, Flow, Email string }
			}
		}
		Outbounds []struct{ Protocol, Tag string }
		Routing   struct {
			Rules []struct {
				IP          []netip.Prefix
				OutboundTag string
			}
		}
	}
	if json.Unmarshal(data, &config) != nil || len(config.Inbounds) != 1 {
		t.Fatal("expected one inbound")
	}
	clients := config.Inbounds[0].Settings.Clients
	if len(clients) != 1 || clients[0].Email != profileHandle("alpha") || clients[0].ID != id || clients[0].Flow != "xtls-rprx-vision" {
		t.Fatal("wrong client")
	}
	rules := config.Routing.Rules
	if len(config.Outbounds) != 2 || config.Outbounds[0].Protocol != "blackhole" || config.Outbounds[1].Protocol != "freedom" ||
		len(rules) != 1 || len(rules[0].IP) != 1 || rules[0].IP[0] != c.Routes[0] || rules[0].OutboundTag != config.Outbounds[1].Tag {
		t.Fatal("unsafe routing")
	}
	reject := func(cfg Config, users map[string]string) {
		t.Helper()
		if data, err := cfg.serverJSON(users); err == nil || data != nil {
			t.Fatal("accepted invalid configuration")
		}
	}
	reject(c, map[string]string{"a": id, "b": id})
	reject(c, map[string]string{"a": "invalid"})
	bad := c
	bad.Reality.PublicKey = syntheticPublicKey(3)
	reject(bad, active)
	for _, routes := range [][]netip.Prefix{nil, {{}}, {netip.MustParsePrefix("0.0.0.0/0")}, {netip.MustParsePrefix("192.0.2.1/24")}} {
		bad = c
		bad.Routes = routes
		reject(bad, active)
	}
}

func TestXrayProfileHandles(t *testing.T) {
	a, b := profileHandle("alpha"), profileHandle("ALPHA")
	if a == "" || a == "alpha" || a != profileHandle("alpha") || strings.EqualFold(a, b) {
		t.Fatal("Xray needs distinct stable case-insensitive handles")
	}
}
