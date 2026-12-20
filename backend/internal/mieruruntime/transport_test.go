package mieruruntime

import (
	"context"
	"crypto/rand"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/enfein/mieru/v3/apis/client"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestLiveRevocation(t *testing.T) {
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	echo, e := net.Listen("tcp4", "127.0.0.1:0")
	check(e)
	defer echo.Close()
	go func() {
		for {
			c, e := echo.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	vm := os.Getenv("AVARI_MIERU_VM")
	var g interface {
		Ensure(context.Context, string, profiles.Profile) error
		Export(context.Context, profiles.Profile) ([]byte, error)
		Observe(context.Context, string) (*profiles.Profile, error)
	}
	if vm != "" {
		remote := runtimeport.NewClient(filepath.Join(vm, "runtime.sock"))
		caps, err := remote.Capabilities(t.Context())
		check(err)
		if len(caps.Protocols) != 1 || caps.Protocols[0] != "mieru" || !caps.Export {
			t.Fatal("unexpected capabilities")
		}
		g = remote
	} else {
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		check(e)
		addr := l.Addr().(*net.TCPAddr).AddrPort()
		check(l.Close())
		key := make([]byte, 32)
		_, e = rand.Read(key)
		check(e)
		local, e := Open(filepath.Join(t.TempDir(), "gate.db"), key, Config{Listen: addr, Endpoint: addr, Owner: "owner", Routes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}})
		check(e)
		defer local.Close()
		g = local
	}
	a := profiles.Profile{ID: "first", OwnerID: "owner", Protocol: "mieru", Version: 1}
	b := a
	b.ID = "second"
	dial := func(p profiles.Profile) net.Conn {
		op := p.ID + ":" + strconv.FormatUint(p.Version, 10)
		check(g.Ensure(t.Context(), op, p))
		data, e := g.Export(t.Context(), p)
		check(e)
		check(g.Ensure(t.Context(), op, p))
		again, e := g.Export(t.Context(), p)
		check(e)
		if string(data) != string(again) {
			t.Fatal("retry changed credential")
		}
		var profile pb.ClientProfile
		check(protojson.Unmarshal(data, &profile))
		cl := client.NewClient()
		check(cl.Store(&client.ClientConfig{Profile: &profile}))
		check(cl.Start())
		t.Cleanup(func() { cl.Stop() })
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		c, e := cl.DialContext(ctx, echo.Addr())
		check(e)
		t.Cleanup(func() { c.Close() })
		return c
	}
	ping := func(c net.Conn) {
		t.Helper()
		check(c.SetDeadline(time.Now().Add(3 * time.Second)))
		_, e := c.Write([]byte("ok"))
		check(e)
		var buf [2]byte
		_, e = io.ReadFull(c, buf[:])
		check(e)
		if string(buf[:]) != "ok" {
			t.Fatal("echo mismatch")
		}
	}
	first, other := dial(a), dial(b)
	ping(first)
	ping(other)
	closed := func(conn net.Conn) {
		t.Helper()
		check(conn.SetReadDeadline(time.Now().Add(3 * time.Second)))
		if _, e := conn.Read(make([]byte, 1)); e == nil {
			t.Fatal("retired session active")
		} else if n, ok := e.(net.Error); ok && n.Timeout() {
			t.Fatal("retired session not closed")
		}
	}
	a.Version, a.RotatedAt = 2, 2
	rotated := dial(a)
	closed(first)
	ping(rotated)
	ping(other)
	a.Version++
	a.Revoked = true
	check(g.Ensure(t.Context(), "revoke", a))
	closed(rotated)
	ping(other)
	if vm != "" {
		trigger := filepath.Join(vm, "events", "restart")
		check(os.WriteFile(trigger, nil, 0600))
		for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			if _, err := os.Stat(trigger + ".ok"); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("runtime restart timeout")
			}
		}
		ping(dial(b))
	}
	observed, e := g.Observe(t.Context(), a.ID)
	check(e)
	if observed == nil || *observed != a {
		t.Fatal("revoke not observed")
	}
	if _, err := g.Export(t.Context(), a); err == nil {
		t.Fatal("revoked export")
	}
}
