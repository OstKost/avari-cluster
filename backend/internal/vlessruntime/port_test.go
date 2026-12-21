package vlessruntime

import (
	"crypto/rand"
	"github.com/OstKost/avari-cluster/backend/internal/lab/xraytest"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/managed"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
)

func TestVLESSPort(t *testing.T) {
	base := os.Getenv("AVARI_VLESS_VM")
	path := os.Getenv("AVARI_TEST_XRAY")
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	var restart func()
	if base == "" {
		base = t.TempDir()
		cfg := coreConfig(t)
		cfg.Owner = "owner"
		key := make([]byte, 32)
		_, e := rand.Read(key)
		check(e)
		var stop func()
		restart = func() {
			if stop != nil {
				stop()
			}
			gate, e := Open(filepath.Join(base, "state.db"), key, cfg)
			check(e)
			group := &managed.Group{Adapters: map[string]managed.Adapter{"vless": gate}}
			l, e := net.Listen("unix", filepath.Join(base, "s"))
			check(e)
			srv := runtimeport.NewServer(group, func(*net.UnixConn) bool { return true })
			go srv.Serve(l)
			stop = func() { srv.Close(); l.Close(); check(group.Close()) }
		}
		defer func() {
			if stop != nil {
				stop()
			}
		}()
	} else {
		if path == "" {
			t.Fatal("missing Xray client")
		}
		fallback := httptest.NewUnstartedServer(http.NotFoundHandler())
		fallback.Listener.Close()
		var e error
		fallback.Listener, e = net.Listen("tcp4", "127.0.0.1:24449")
		check(e)
		fallback.EnableHTTP2 = true
		fallback.StartTLS()
		defer fallback.Close()
		phase := 0
		restart = func() {
			marker := filepath.Join(base, "events", []string{"start", "restart", "recover"}[phase])
			phase++
			check(os.WriteFile(marker, nil, 0600))
			for i := 0; i < 200; i++ {
				if _, e := os.Stat(marker + ".ok"); e == nil {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatal("runtime restart timed out")
		}
	}
	restart()
	client := runtimeport.NewClient(filepath.Join(base, "s"))
	caps, e := client.Capabilities(ctx)
	check(e)
	if !caps.Export || len(caps.Protocols) != 1 || caps.Protocols[0] != "vless" {
		t.Fatal("invalid capabilities")
	}
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "vless-ok") }))
	defer destination.Close()
	probe := func(link []byte, allowed bool) {
		t.Helper()
		if path == "" {
			return
		}
		addr := xraytest.ExportedProxy(t, path, string(link))
		proxy := url.URL{Scheme: "socks5", Host: addr.String()}
		tr := &http.Transport{Proxy: http.ProxyURL(&proxy), DisableKeepAlives: true}
		timeout := 4 * time.Second
		if allowed {
			timeout = 12 * time.Second
		}
		res, e := (&http.Client{Transport: tr, Timeout: timeout}).Get(destination.URL)
		if !allowed && !xraytest.PeerClosed(e) {
			if res != nil {
				res.Body.Close()
			}
			t.Fatalf("expected peer closure, got %T", e)
		}
		ok := false
		if e == nil {
			defer res.Body.Close()
			body, e := io.ReadAll(res.Body)
			ok = e == nil && string(body) == "vless-ok"
		}
		if ok != allowed {
			t.Fatalf("unexpected access, expected %t", allowed)
		}
	}
	p := profiles.Profile{ID: "first", OwnerID: "owner", Version: 1, Protocol: "vless"}
	check(client.Ensure(ctx, "create", p))
	original, e := client.Export(ctx, p)
	check(e)
	probe(original, true)
	control := p
	control.ID = "control"
	check(client.Ensure(ctx, "create-control", control))
	baseline, e := client.Export(ctx, control)
	check(e)
	verifyControl := func() {
		t.Helper()
		current, err := client.Export(ctx, control)
		check(err)
		if string(current) != string(baseline) {
			t.Fatal("unrelated credential changed")
		}
		probe(baseline, true)
	}
	verifyControl()
	next := p
	next.Version = 2
	next.RotatedAt = 2
	check(client.Ensure(ctx, "rotate", next))
	rotated, e := client.Export(ctx, next)
	check(e)
	if string(original) == string(rotated) {
		t.Fatal("credential reused")
	}
	restart()
	check(client.Ensure(ctx, "rotate", next))
	restored, e := client.Export(ctx, next)
	check(e)
	if string(restored) != string(rotated) {
		t.Fatal("rotation lost")
	}
	probe(restored, true)
	probe(original, false)
	verifyControl()
	revoked := next
	revoked.Version++
	revoked.Revoked = true
	check(client.Ensure(ctx, "revoke", revoked))
	restart()
	check(client.Ensure(ctx, "create", p))
	got, e := client.Observe(ctx, p.ID)
	check(e)
	if got == nil || *got != revoked {
		t.Fatal("stale replay")
	}
	if data, e := client.Export(ctx, next); e == nil || len(data) != 0 {
		t.Fatal("revoked export")
	}
	verifyControl()
	probe(rotated, false)
	verifyControl()
}
