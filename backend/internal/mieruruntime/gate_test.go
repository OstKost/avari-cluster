package mieruruntime

import (
	"bytes"
	"crypto/rand"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestDurableLifecycle(t *testing.T) {
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	check(e)
	addr := l.Addr().(*net.TCPAddr).AddrPort()
	check(l.Close())
	cfg := Config{Owner: "b", Listen: addr, Endpoint: addr, Routes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}
	key := make([]byte, 32)
	_, e = rand.Read(key)
	check(e)
	path := filepath.Join(t.TempDir(), "mieru.db")
	g, e := Open(path, key, cfg)
	check(e)
	defer func() {
		if g != nil {
			g.Close()
		}
	}()
	if other, e := Open(path, key, cfg); e == nil {
		other.Close()
		t.Fatal("second writer")
	}
	p := profiles.Profile{ID: "first", OwnerID: "b", Version: 1, Protocol: "mieru"}
	export := func() string {
		data, e := g.Export(ctx, p)
		check(e)
		var profile pb.ClientProfile
		check(protojson.Unmarshal(data, &profile))
		if profile.GetProfileName() != p.ID || profile.GetUser().GetPassword() == "" || profile.GetServers()[0].GetPortBindings()[0].GetPort() != int32(addr.Port()) {
			t.Fatal("invalid export")
		}
		return profile.GetUser().GetPassword()
	}
	check(g.Ensure(ctx, "create", p))
	original := export()
	check(g.Ensure(ctx, "create", p))
	if export() != original {
		t.Fatal("unstable retry")
	}
	next := p
	next.Version = 2
	next.RotatedAt = 2
	if !errors.Is(g.Ensure(ctx, "create", next), profiles.ErrOperationIDReuse) {
		t.Fatal("reuse")
	}
	_, e = g.db.Exec("CREATE TRIGGER reject_op BEFORE INSERT ON operations BEGIN SELECT RAISE(ABORT,'rollback'); END")
	check(e)
	if g.Ensure(ctx, "rotate", next) == nil || export() != original {
		t.Fatal("rollback failed")
	}
	_, e = g.db.Exec("DROP TRIGGER reject_op")
	check(e)
	check(g.Ensure(ctx, "rotate", next))
	p = next
	rotated := export()
	if rotated == original {
		t.Fatal("credential reused")
	}
	check(g.Close())
	g = nil
	data, e := os.ReadFile(path)
	check(e)
	if bytes.Contains(data, []byte(original)) || bytes.Contains(data, []byte(rotated)) {
		t.Fatal("plaintext credential")
	}
	if wrong, e := Open(path, make([]byte, 32), cfg); e == nil {
		wrong.Close()
		t.Fatal("wrong key")
	}
	changed := cfg
	changed.Routes = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	if other, err := Open(path, key, changed); err == nil {
		other.Close()
		t.Fatal("route change accepted")
	}
	g, e = Open(path, key, cfg)
	check(e)
	if export() != rotated {
		t.Fatal("lost credential")
	}
	p.Version++
	p.Revoked = true
	check(g.Ensure(ctx, "revoke", p))
	// Simulate a durable commit with the previous generation still published.
	g.active[p.ID] = rotated
	g.publish(g.active)
	check(g.Ensure(ctx, "revoke", p))
	if len(g.tr.users) != 0 || len(g.active) != 0 {
		t.Fatal("replayed revoke left live credential")
	}
	check(g.Close())
	g = nil
	g, e = Open(path, key, cfg)
	check(e)
	check(g.Ensure(ctx, "rotate", next))
	got, e := g.Observe(ctx, p.ID)
	check(e)
	if got == nil || *got != p || len(g.tr.users) != 0 {
		t.Fatal("replayed rotation after revoke")
	}
}

func TestBlockedProfileStaysBlockedAfterRestart(t *testing.T) {
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	check(e)
	addr := l.Addr().(*net.TCPAddr).AddrPort()
	check(l.Close())
	cfg := Config{Owner: "b", Listen: addr, Endpoint: addr, Routes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}
	key := make([]byte, 32)
	_, e = rand.Read(key)
	check(e)
	path := filepath.Join(t.TempDir(), "mieru.db")
	g, e := Open(path, key, cfg)
	check(e)
	p := profiles.Profile{ID: "blocked", OwnerID: "b", Version: 1, Protocol: "mieru"}
	check(g.Ensure(ctx, "create", p))
	blocked := p
	blocked.Version, blocked.Blocked = 2, true
	check(g.Ensure(ctx, "block", blocked))
	if len(g.active) != 0 || len(g.tr.users) != 0 {
		t.Fatal("blocked profile active before restart")
	}
	check(g.Close())
	g, e = Open(path, key, cfg)
	check(e)
	defer g.Close()
	if len(g.active) != 0 || len(g.tr.users) != 0 {
		t.Fatal("blocked profile reactivated after restart")
	}
	if _, e := g.Export(ctx, blocked); e == nil {
		t.Fatal("blocked profile exported after restart")
	}
	got, e := g.Observe(ctx, blocked.ID)
	if e != nil || got == nil || *got != blocked {
		t.Fatalf("blocked state lost: %+v %v", got, e)
	}
}
