// Package xraytest launches a disposable Xray client from a synthetic export.
package xraytest

import (
	"bytes"
	"encoding/json"
	"net"
	"net/netip"
	"net/url"
	"os/exec"
	"testing"
	"time"
)

func Loopback(t *testing.T) netip.AddrPort {
	t.Helper()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).AddrPort()
}

func Start(t *testing.T, path string, config []byte, addr netip.AddrPort) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), path, "run", "-format", "json", "-config", "stdin:")
	cmd.Stdin = bytes.NewReader(config)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { cmd.Process.Kill(); <-done })
	for i := 0; i < 100; i++ {
		select {
		case err := <-done:
			close(done)
			t.Fatalf("Xray exited: %v", err)
		case <-time.After(25 * time.Millisecond):
		}
		conn, e := net.DialTimeout("tcp", addr.String(), 100*time.Millisecond)
		if e == nil {
			conn.Close()
			return
		}
	}
	t.Fatal("Xray listener unavailable")
}

func ExportedProxy(t *testing.T, path, link string) netip.AddrPort {
	t.Helper()
	u, e := url.Parse(link)
	if e != nil {
		t.Fatal("invalid export")
	}
	endpoint, e := netip.ParseAddrPort(u.Host)
	if e != nil {
		t.Fatal("invalid endpoint")
	}
	q := u.Query()
	socks := Loopback(t)
	type obj = map[string]any
	out := obj{"protocol": "vless", "settings": obj{"address": u.Hostname(), "port": endpoint.Port(), "id": u.User.Username(), "encryption": q.Get("encryption"), "flow": q.Get("flow")}, "streamSettings": obj{"network": q.Get("type"), "security": q.Get("security"), "realitySettings": obj{"serverName": q.Get("sni"), "fingerprint": q.Get("fp"), "publicKey": q.Get("pbk"), "shortId": q.Get("sid")}}}
	client, e := json.Marshal(obj{"inbounds": []obj{{"listen": "127.0.0.1", "port": socks.Port(), "protocol": "socks"}}, "outbounds": []obj{out}})
	if e != nil {
		t.Fatal(e)
	}
	Start(t, path, client, socks)
	return socks
}
