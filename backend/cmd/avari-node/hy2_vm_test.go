package main

import (
	"bufio"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/apernet/hysteria/core/v2/client"
	hyerrors "github.com/apernet/hysteria/core/v2/errors"
)

// Probe the Owner export from the isolated client namespace. An unreachable
// server must never count as a successful revocation.
func probeHy2(t *testing.T, vm string, data []byte, allow bool) {
	t.Helper()
	var cfg struct {
		Server, Auth string
		TLS          struct{ SNI string }
	}
	if json.Unmarshal(data, &cfg) != nil || cfg.Server != "192.0.2.100:24443" || cfg.Auth == "" || cfg.TLS.SNI != "hy2.test" {
		t.Fatal("invalid Hy2 export")
	}
	roots := x509.NewCertPool()
	cert, err := os.ReadFile(filepath.Join(vm, "cert.pem"))
	if err != nil || !roots.AppendCertsFromPEM(cert) {
		t.Fatal("missing guest CA")
	}
	addr, err := net.ResolveUDPAddr("udp4", cfg.Server)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := client.NewClient(&client.Config{Auth: cfg.Auth, ServerAddr: addr, TLSConfig: client.TLSConfig{ServerName: cfg.TLS.SNI, RootCAs: roots}})
	if c != nil {
		defer c.Close()
	}
	if !allow {
		var denied hyerrors.AuthError
		if !errors.As(err, &denied) {
			t.Fatalf("expected Hy2 authentication denial, got %T", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("Hy2 authentication failed: %T", err)
	}
	conn, err := c.TCP("10.77.0.1:8080")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(conn, "GET / HTTP/1.0\r\nHost: lab\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
}
