package cascaderuntime

import (
	"encoding/binary"
	"net/netip"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
)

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
