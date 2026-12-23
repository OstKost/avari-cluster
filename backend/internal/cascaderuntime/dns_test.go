package cascaderuntime

import (
	"encoding/binary"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
)

func TestDriverPolicyScriptReplacesTableAtomically(t *testing.T) {
	d := NewLinuxDriver(testFileConfig())
	script := d.policyScript(testFileConfig().Policy, d.mark)
	if !strings.HasPrefix(script, "table inet avari_cascade {}\ndelete table inet avari_cascade\ntable inet avari_cascade {\n") {
		t.Fatalf("policy script is not a single atomic table replacement: %q", script)
	}
	if strings.Count(script, "delete table") != 1 {
		t.Fatalf("unexpected delete count: %q", script)
	}
}

func TestPolicyScriptNeverClassifiesLocalOutput(t *testing.T) {
	d := NewLinuxDriver(testFileConfig())
	script := d.policyScript(testFileConfig().Policy, d.mark)
	if strings.Contains(script, "hook output") || strings.Contains(script, "output_guard") {
		t.Fatalf("policy must not classify local host output: %q", script)
	}
	if !strings.Contains(script, "type filter hook prerouting priority mangle") {
		t.Fatalf("missing forwarded-traffic classifier: %q", script)
	}
	if strings.Count(script, "jump classify") != 1 {
		t.Fatalf("classify must only be reached from prerouting: %q", script)
	}
}

func TestPolicyScriptInstallsDirectRuleForClientReturnTraffic(t *testing.T) {
	cfg := testFileConfig()
	cfg.Policy.Rules = append([]cascade.Rule(nil), cfg.Policy.Rules...)
	cfg.Policy.Rules = append(cfg.Policy.Rules, cascade.Rule{Kind: "ip-cidr", Value: "10.77.0.0/24", Action: cascade.Direct})
	d := NewLinuxDriver(cfg)
	script := d.policyScript(cfg.Policy, d.mark)
	if !strings.Contains(script, "ip daddr 10.77.0.0/24 meta mark set 0 return") {
		t.Fatalf("missing direct client-pool rule: %q", script)
	}
}

func TestPolicyScriptLoadsDirectIPListAfterRules(t *testing.T) {
	cfg := testFileConfig()
	cfg.Policy.Rules = []cascade.Rule{{Kind: "ip-cidr", Value: "198.51.100.0/24", Action: cascade.Direct}}
	path := t.TempDir() + "/ru.zone"
	if err := os.WriteFile(path, []byte("203.0.113.0/24\ninvalid\n198.51.100.0/24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.DirectIPListFile = path
	d := NewLinuxDriver(cfg)
	script := d.policyScript(cfg.Policy, d.mark)
	if !strings.Contains(script, "ip daddr 198.51.100.0/24 meta mark set 0 return\n  ip daddr @ru_direct_v4 meta mark set 0 return") {
		t.Fatalf("direct list must follow explicit policy rules: %q", script)
	}
	loaded, err := d.policyScriptWithList(cfg.Policy, d.mark)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loaded, "add element inet avari_cascade ru_direct_v4 { 203.0.113.0/24, 198.51.100.0/24 }") {
		t.Fatalf("missing direct list elements: %q", loaded)
	}
}

func TestPolicyScriptScopesClassificationToClientInterface(t *testing.T) {
	cfg := testFileConfig()
	cfg.ClientInterface = "awg0"
	d := NewLinuxDriver(cfg)
	script := d.policyScript(cfg.Policy, d.mark)
	if !strings.Contains(script, `iifname "awg0" jump classify`) {
		t.Fatalf("missing interface-scoped classify: %q", script)
	}
}

func TestRulePresentParsesIPRuleOutput(t *testing.T) {
	out := "0:\tfrom all lookup local\n1000:\tfrom all fwmark 0x1cac lookup 1000\n32766:\tfrom all lookup main\n"
	if !rulePresent(out, 0x1cac, 1000) {
		t.Fatal("matching rule not found")
	}
	if rulePresent(out, 0x1cac, 1001) || rulePresent(out, 0x1cad, 1000) {
		t.Fatal("unexpected rule match")
	}
}

func TestDNSQuestionAndAnswers(t *testing.T) {
	labels := []string{"api", "direct", "example", "test"}
	query := make([]byte, 12)
	binary.BigEndian.PutUint16(query[4:6], 1)
	for _, label := range labels {
		query = append(query, byte(len(label)))
		query = append(query, label...)
	}
	query = append(query, 0, 0, 1, 0, 1)
	name, qtype, ok := dnsQuestion(query)
	if !ok || qtype != 1 || name != "api.direct.example.test" {
		t.Fatalf("question: %q %d %v", name, qtype, ok)
	}
	resp := append([]byte(nil), query...)
	binary.BigEndian.PutUint16(resp[2:4], 0x8180)
	binary.BigEndian.PutUint16(resp[6:8], 1)
	resp = append(resp, 0xc0, 0x0c, 0x00, 0x01, 0x00, 0x01)
	ttl := make([]byte, 4)
	binary.BigEndian.PutUint32(ttl, 45)
	resp = append(resp, ttl...)
	resp = append(resp, 0x00, 0x04, 10, 90, 0, 30)
	ips, gotTTL := dnsAnswersA(resp)
	if len(ips) != 1 || ips[0] != netip.MustParseAddr("10.90.0.30") || gotTTL != 45*time.Second {
		t.Fatalf("answers: %v %v", ips, gotTTL)
	}
}

func TestPolicyDomainSuffixRoute(t *testing.T) {
	cfg := FileConfig{
		CascadeID: "c1", Protocol: "awg",
		Policy: cascade.Policy{Version: 1, Rules: []cascade.Rule{
			{Kind: "domain-suffix", Value: "direct.example.test", Action: cascade.Direct},
			{Kind: "domain-suffix", Value: "cascade.example.test", Action: cascade.Cascade},
			{Kind: "ip-cidr", Value: "10.90.0.20/32", Action: cascade.Direct},
		}},
		Exits: []ExitConfig{{ID: "exit-1", Interface: "ce1", ProbeURL: "http://10.90.0.10/health"}},
	}
	if cfg.Validate() != nil {
		t.Fatal("valid config rejected")
	}
	g := &Gate{cfg: cfg}
	if got := g.Route("api.direct.example.test", 443, "tcp"); got != cascade.Direct {
		t.Fatalf("direct suffix: %s", got)
	}
	if got := g.Route("node.cascade.example.test", 443, "tcp"); got != cascade.Cascade {
		t.Fatalf("cascade suffix: %s", got)
	}
	if got := g.Route("10.90.0.20", 443, "tcp"); got != cascade.Direct {
		t.Fatalf("ip direct: %s", got)
	}
	if got := g.Route("unknown.example", 443, "tcp"); got != cascade.Cascade {
		t.Fatalf("default must fail closed to cascade: %s", got)
	}
}

func TestTunnelConfigValidation(t *testing.T) {
	base := FileConfig{
		CascadeID: "h1", Protocol: "hy2",
		Policy: cascade.Policy{Version: 1},
		Exits:  []ExitConfig{{ID: "exit-1", ProbeURL: "http://10.90.0.10/health", Tunnel: &TunnelConfig{Server: "10.200.1.2:24443", Auth: "t", ServerName: "hy2.test", CAFile: "/root/ca.pem"}}},
	}
	if base.Validate() != nil {
		t.Fatal("valid hy2 tunnel rejected")
	}
	bad := base
	bad.Exits = append([]ExitConfig(nil), base.Exits...)
	tunnel := *base.Exits[0].Tunnel
	tunnel.Auth = ""
	bad.Exits[0].Tunnel = &tunnel
	if bad.Validate() == nil {
		t.Fatal("missing hy2 auth accepted")
	}
	mieru := FileConfig{CascadeID: "m1", Protocol: "mieru", Policy: cascade.Policy{Version: 1}, Exits: []ExitConfig{{ID: "exit-1", ProbeURL: "http://10.90.0.10/health", Tunnel: &TunnelConfig{Server: "10.200.1.2:24444", User: "u", Password: "p"}}}}
	if mieru.Validate() != nil {
		t.Fatal("valid mieru tunnel rejected")
	}
}
