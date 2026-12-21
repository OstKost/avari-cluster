package vlessruntime

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"
)

func loopback(t *testing.T) netip.AddrPort {
	t.Helper()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).AddrPort()
}

func startXray(t *testing.T, path string, config []byte, addr netip.AddrPort) {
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

func TestXrayDirect(t *testing.T) {
	path := os.Getenv("AVARI_TEST_XRAY")
	if path == "" {
		t.Skip("set AVARI_TEST_XRAY to Xray executable")
	}
	fallback := httptest.NewUnstartedServer(http.NotFoundHandler())
	fallback.EnableHTTP2 = true
	fallback.StartTLS()
	defer fallback.Close()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	addr := loopback(t)
	c := Config{Listen: addr, Target: fallback.Listener.Addr().(*net.TCPAddr).AddrPort(), PrivateKey: key, Routes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, Reality: validRealityForTest(t)}
	c.Reality.Endpoint = addr
	c.Reality.PublicKey = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	id := randomUUIDv4(t)
	data, err := c.serverJSON(map[string]string{"alpha": id})
	if err != nil {
		t.Fatal(err)
	}
	startXray(t, path, data, addr)
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "direct-ok") }))
	defer destination.Close()
	request := func(id string) bool {
		socks := clientProxy(t, path, c, id)
		proxy := url.URL{Scheme: "socks5", Host: socks.String()}
		transport := &http.Transport{Proxy: http.ProxyURL(&proxy), DisableKeepAlives: true}
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", destination.URL, nil)
		res, e := transport.RoundTrip(req)
		if e != nil {
			return false
		}
		defer res.Body.Close()
		body, e := io.ReadAll(res.Body)
		return e == nil && string(body) == "direct-ok"
	}
	if !request(id) {
		t.Fatal("issued profile failed")
	}
	if request(randomUUIDv4(t)) {
		t.Fatal("unknown profile connected")
	}
	if !request(id) {
		t.Fatal("valid profile stopped working")
	}
}

func clientProxy(t *testing.T, path string, c Config, id string) netip.AddrPort {
	t.Helper()
	link, e := c.Reality.URI("alpha", id)
	if e != nil {
		t.Fatal(e)
	}
	return exportedProxy(t, path, link)
}
func exportedProxy(t *testing.T, path, link string) netip.AddrPort {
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
	socks := loopback(t)
	type obj = map[string]any
	out := obj{"protocol": "vless", "settings": obj{"address": u.Hostname(), "port": endpoint.Port(), "id": u.User.Username(), "encryption": q.Get("encryption"), "flow": q.Get("flow")}, "streamSettings": obj{"network": q.Get("type"), "security": q.Get("security"), "realitySettings": obj{"serverName": q.Get("sni"), "fingerprint": q.Get("fp"), "publicKey": q.Get("pbk"), "shortId": q.Get("sid")}}}
	client, e := json.Marshal(obj{"inbounds": []obj{{"listen": "127.0.0.1", "port": socks.Port(), "protocol": "socks"}}, "outbounds": []obj{out}})
	if e != nil {
		t.Fatal(e)
	}
	startXray(t, path, client, socks)
	return socks
}
