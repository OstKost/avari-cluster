package vlessruntime

import (
	"bytes"
	"crypto/rand"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestDurableLifecycle(t *testing.T) {
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	cfg := coreConfig(t)
	cfg.Owner = "b"
	key := make([]byte, 32)
	_, e := rand.Read(key)
	check(e)
	path := filepath.Join(t.TempDir(), "vless.db")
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
	p := profiles.Profile{ID: "first", OwnerID: "b", Version: 1, Protocol: "vless"}
	export := func() string {
		data, e := g.Export(ctx, p)
		check(e)
		u, err := url.Parse(string(data))
		if err != nil || u.Scheme != "vless" || u.Fragment != p.ID || u.Host != cfg.Reality.Endpoint.String() || u.User.Username() == "" {
			t.Fatal("invalid export")
		}
		return u.User.Username()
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
	g.tr.users = failedAdd{g.tr.users}
	if g.Ensure(ctx, "rotate", next) == nil {
		t.Fatal("uncertain rotation accepted")
	}
	if _, err := g.Export(ctx, p); err == nil {
		t.Fatal("old profile exported during failed rotation")
	}
	check(g.Recover(ctx))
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
	check(g.tr.replace(p.ID, rotated))
	check(g.Ensure(ctx, "revoke", p))
	if !g.tr.matches(p.ID, "") {
		t.Fatal("replayed revoke left live credential")
	}
	check(g.Close())
	g = nil
	g, e = Open(path, key, cfg)
	check(e)
	check(g.Ensure(ctx, "rotate", next))
	got, e := g.Observe(ctx, p.ID)
	check(e)
	if got == nil || *got != p || !g.tr.matches(p.ID, "") {
		t.Fatal("replayed rotation after revoke")
	}
}

func TestVaultIsolation(t *testing.T) {
	ctx := t.Context()
	cfg := coreConfig(t)
	cfg.Owner = "owner"
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "state.db")
	g, err := Open(path, key, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	p := profiles.Profile{ID: "first", OwnerID: cfg.Owner, Version: 1, Protocol: "vless"}
	other := p
	other.OwnerID = "other"
	if g.Ensure(ctx, "create", other) == nil {
		t.Fatal("foreign owner accepted")
	}
	if err = g.Ensure(ctx, "create", p); err != nil {
		t.Fatal(err)
	}
	engine := g.tr
	if err = g.Recover(ctx); err != nil || g.tr != engine {
		t.Fatal("healthy runtime replaced")
	}
	if _, err = g.db.Exec("UPDATE operations SET profile=(SELECT data FROM profiles WHERE id='first')"); err != nil {
		t.Fatal(err)
	}
	if g.Ensure(ctx, "create", p) == nil {
		t.Fatal("cross-table substitution accepted")
	}
	if _, err = g.db.Exec("UPDATE profiles SET data=randomblob(32)"); err != nil {
		t.Fatal(err)
	}
	if g.Recover(ctx) == nil || g.tr != nil {
		t.Fatal("unreadable state still serving")
	}
	if data, err := g.Export(ctx, p); err == nil || data != nil {
		t.Fatal("unverified export")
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
	cfg := coreConfig(t)
	cfg.Owner = "b"
	key := make([]byte, 32)
	_, e := rand.Read(key)
	check(e)
	path := filepath.Join(t.TempDir(), "vless.db")
	g, e := Open(path, key, cfg)
	check(e)
	p := profiles.Profile{ID: "blocked", OwnerID: "b", Version: 1, Protocol: "vless"}
	check(g.Ensure(ctx, "create", p))
	blocked := p
	blocked.Version, blocked.Blocked = 2, true
	check(g.Ensure(ctx, "block", blocked))
	check(g.Close())
	g, e = Open(path, key, cfg)
	check(e)
	defer g.Close()
	if !g.tr.matches(blocked.ID, "") {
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

func TestReplayAfterStoppedCoreFailsClosed(t *testing.T) {
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	cfg := coreConfig(t)
	cfg.Owner = "b"
	key := make([]byte, 32)
	_, e := rand.Read(key)
	check(e)
	path := filepath.Join(t.TempDir(), "vless.db")
	g, e := Open(path, key, cfg)
	check(e)
	defer g.Close()
	p := profiles.Profile{ID: "op", OwnerID: "b", Version: 1, Protocol: "vless"}
	check(g.Ensure(ctx, "create", p))
	check(g.stop())
	if err := g.Ensure(ctx, "create", p); err == nil {
		t.Fatal("replay reported success without a running core")
	}
	check(g.Recover(ctx))
	got, err := g.Observe(ctx, p.ID)
	if err != nil || got == nil || *got != p {
		t.Fatalf("recovery failed: %+v %v", got, err)
	}
}
