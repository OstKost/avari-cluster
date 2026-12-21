package vlessruntime

import (
	"github.com/OstKost/avari-cluster/backend/internal/lab/xraytest"

	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"

	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"

	"testing"
	"time"
)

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
	addr := xraytest.Loopback(t)
	c := Config{Listen: addr, Target: fallback.Listener.Addr().(*net.TCPAddr).AddrPort(), PrivateKey: key, Routes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, Reality: validRealityForTest(t)}
	c.Reality.Endpoint = addr
	c.Reality.PublicKey = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	id := randomUUIDv4(t)
	data, err := c.serverJSON(map[string]string{"alpha": id})
	if err != nil {
		t.Fatal(err)
	}
	xraytest.Start(t, path, data, addr)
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
			if !xraytest.PeerClosed(e) {
				t.Fatalf("inconclusive transport error: %T", e)
			}
			return false
		}
		defer res.Body.Close()
		body, e := io.ReadAll(res.Body)
		if e != nil || string(body) != "direct-ok" {
			t.Fatal("unexpected HTTP response")
		}
		return true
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
	return xraytest.ExportedProxy(t, path, link)
}
