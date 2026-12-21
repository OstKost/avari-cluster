package main

import (
	"context"
	"io"
	"net"
	"net/url"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/lab/xraytest"
	"golang.org/x/net/proxy"
)

func vlessID(t *testing.T, data []byte, name string) []byte {
	t.Helper()
	u, e := url.Parse(string(data))
	if e != nil || u.Scheme != "vless" || u.Host != "192.0.2.100:24448" || u.Fragment != name || u.User.Username() == "" {
		t.Fatal("invalid cluster export")
	}
	return []byte(u.User.Username())
}
func dialVLESS(t *testing.T, data []byte, name string, allow bool) net.Conn {
	t.Helper()
	vlessID(t, data, name)
	addr := xraytest.ExportedProxy(t, "/usr/local/libexec/avari-lab/xray", string(data))
	d, e := proxy.SOCKS5("tcp", addr.String(), nil, &net.Dialer{Timeout: time.Second})
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	conn, e := d.(proxy.ContextDialer).DialContext(ctx, "tcp", "10.77.0.1:8081")
	if e != nil {
		t.Fatal("local SOCKS connection failed")
	}
	t.Cleanup(func() { conn.Close() })
	timeout := 4 * time.Second
	if allow {
		timeout = 12 * time.Second
	}
	conn.SetDeadline(time.Now().Add(timeout))
	_, e = io.WriteString(conn, "test")
	var b [4]byte
	if e == nil {
		_, e = io.ReadFull(conn, b[:])
	}
	if allow && (e != nil || string(b[:]) != "test") {
		t.Fatal("VLESS echo unavailable")
	}
	if !allow && !xraytest.PeerClosed(e) {
		t.Fatalf("expected peer closure on retired credential, got %T", e)
	}
	return conn
}
