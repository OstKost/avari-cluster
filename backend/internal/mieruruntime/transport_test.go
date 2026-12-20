package mieruruntime

import (
	"context"
	"crypto/rand"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"io"
	"net"
	"net/netip"
	"path/filepath"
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
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	check(e)
	addr := l.Addr().(*net.TCPAddr).AddrPort()
	check(l.Close())
	key := make([]byte, 32)
	_, e = rand.Read(key)
	check(e)
	g, e := Open(filepath.Join(t.TempDir(), "gate.db"), key, Config{Listen: addr, Endpoint: addr, Owner: "owner", Routes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}})
	check(e)
	defer g.Close()
	a := profiles.Profile{ID: "first", OwnerID: "owner", Protocol: "mieru", Version: 1}
	b := a
	b.ID = "second"
	dial := func(p profiles.Profile) net.Conn {
		check(g.Ensure(t.Context(), "create-"+p.ID, p))
		data, e := g.Export(t.Context(), p)
		check(e)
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
	a.Version++
	a.Revoked = true
	check(g.Ensure(t.Context(), "revoke", a))
	first.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, e := first.Read(make([]byte, 1)); e == nil {
		t.Fatal("revoked session still active")
	} else if n, ok := e.(net.Error); ok && n.Timeout() {
		t.Fatal("revoked session was not closed")
	}
	ping(other)

}
