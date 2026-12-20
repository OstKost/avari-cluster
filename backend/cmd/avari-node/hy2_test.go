package main

import (
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/apernet/hysteria/core/v2/client"
)

// Exercise the exported configuration without bypassing certificate verification.
func probeHy2(t *testing.T, data []byte, allowed bool) string {
	t.Helper()
	var cfg struct {
		Server, Auth string
		TLS          struct{ SNI string }
	}
	if json.Unmarshal(data, &cfg) != nil || cfg.Server != "127.0.0.1:24443" || cfg.Auth == "" || cfg.TLS.SNI != "hy2.test" {
		t.Fatal("invalid Hy2 export")
	}
	ca, e := os.ReadFile(os.Getenv("AVARI_HY2_CA"))
	roots := x509.NewCertPool()
	if e != nil || !roots.AppendCertsFromPEM(ca) {
		t.Fatal("missing test CA")
	}
	addr, e := net.ResolveUDPAddr("udp", cfg.Server)
	if e != nil {
		t.Fatal(e)
	}
	c, _, e := client.NewClient(&client.Config{Auth: cfg.Auth, ServerAddr: addr, TLSConfig: client.TLSConfig{ServerName: cfg.TLS.SNI, RootCAs: roots}})
	if e != nil {
		if allowed {
			t.Fatal(e)
		}
		return ""
	}
	defer c.Close()
	if !allowed {
		t.Fatal("previous credential still authenticates")
	}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	go func() {
		conn, e := l.Accept()
		if e == nil {
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(4 * time.Second))
			io.Copy(conn, conn)
		}
	}()
	conn, e := c.TCP(l.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, e = io.WriteString(conn, "echo"); e != nil {
		t.Fatal(e)
	}
	var got [4]byte
	if _, e = io.ReadFull(conn, got[:]); e != nil || string(got[:]) != "echo" {
		t.Fatal("Hy2 forwarding failed")
	}
	return cfg.Auth
}
