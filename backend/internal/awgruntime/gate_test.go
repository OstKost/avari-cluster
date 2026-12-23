package awgruntime

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type testDevice struct {
	peers      map[string]string
	writes     int
	loseReply  bool
	direct     []string
	directSync int
}

func (d *testDevice) SetDirectPeers(_ context.Context, addrs []string) error {
	d.direct = append([]string(nil), addrs...)
	d.directSync++
	return nil
}

func (d *testDevice) Peers(context.Context) (map[string]string, error) {
	return maps.Clone(d.peers), nil
}
func (d *testDevice) Set(_ context.Context, key, addr string) error {
	d.writes++
	if addr == "" {
		delete(d.peers, key)
	} else {
		d.peers[key] = addr
	}
	if d.loseReply {
		d.loseReply = false
		return ErrDevice
	}
	return nil
}
func TestVaultRecoveryAndIsolation(t *testing.T) {
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	path := filepath.Join(t.TempDir(), "runtime.db")
	key := make([]byte, 32)
	_, e := rand.Read(key)
	check(e)
	cfg := Config{Owner: "b", ServerPublic: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)), Endpoint: netip.MustParseAddrPort("192.0.2.1:51820"), Pool: netip.MustParsePrefix("10.77.0.0/24")}
	d := &testDevice{peers: map[string]string{}, loseReply: true}
	g, e := Open(path, key, cfg, d)
	check(e)
	if other, err := Open(path, key, cfg, d); err == nil {
		other.Close()
		t.Fatal("second writer")
	}
	p := profiles.Profile{ID: "a", OwnerID: "b", Protocol: "awg", Version: 1}
	if !errors.Is(g.Ensure(ctx, "first", p), ErrDevice) {
		t.Fatal("expected lost reply")
	}
	check(g.Close())
	if other, err := Open(path, make([]byte, 32), cfg, d); err == nil {
		other.Close()
		t.Fatal("accepted wrong key")
	}
	g, e = Open(path, key, cfg, d)
	check(e)
	defer g.Close()
	check(g.Recover(ctx))
	check(g.Ensure(ctx, "first", p))
	if d.writes != 1 {
		t.Fatal("duplicate peer mutation")
	}
	conf, e := g.Export(ctx, p)
	check(e)
	encoded := strings.Fields(string(conf))[3]
	private, e := base64.StdEncoding.DecodeString(encoded)
	check(e)
	raw, e := os.ReadFile(path)
	check(e)
	if len(private) != 32 || bytes.Contains(raw, private) || bytes.Contains(raw, []byte(encoded)) || bytes.Contains(raw, key) {
		t.Fatal("plaintext in runtime storage")
	}
	d.peers["foreign"] = "10.77.0.50/32"
	if g.Recover(ctx) == nil || d.writes != 1 {
		t.Fatal("foreign peer was modified")
	}
	if _, err := g.Export(ctx, p); err == nil {
		t.Fatal("export during drift")
	}
	delete(d.peers, "foreign")
	next := p
	next.Version = 2
	next.Revoked = true
	if !errors.Is(g.Ensure(ctx, "first", next), profiles.ErrOperationIDReuse) {
		t.Fatal("operation ID reused")
	}
	d.loseReply = true
	if g.Ensure(ctx, "revoke", next) == nil {
		t.Fatal("lost remove reply")
	}
	if _, err := g.Export(ctx, p); err == nil {
		t.Fatal("old profile retained")
	}
	check(g.Recover(ctx))
	if _, err := g.Export(ctx, next); err == nil || len(d.peers) != 0 {
		t.Fatal("revoked peer still active")
	}
	check(g.Ensure(ctx, "first", p))
	if observed, e := g.Observe(ctx, p.ID); e != nil || *observed != next {
		t.Fatal("rollback")
	}
}

func TestExportedRoute(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Owner: "b", ServerPublic: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), Endpoint: netip.MustParseAddrPort("192.0.2.1:51820"), Pool: netip.MustParsePrefix("10.77.0.0/24")}
	d := &testDevice{peers: map[string]string{}}
	for _, prefix := range []string{"::/0", "0.0.0.0/0", "10.77.0.64/26", "10.0.0.0/8", "192.0.2.0/24", "198.51.100.1/24", "127.0.0.0/8", "224.0.0.0/4"} {
		cfg.Route = netip.MustParsePrefix(prefix)
		if g, e := Open(filepath.Join(t.TempDir(), "gate.db"), key, cfg, d); e == nil {
			g.Close()
			t.Fatalf("accepted %s", prefix)
		}
	}
	cfg.Route = netip.MustParsePrefix("198.51.100.0/24")
	g, e := Open(filepath.Join(t.TempDir(), "gate.db"), key, cfg, d)
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	p := profiles.Profile{ID: "a", OwnerID: "b", Protocol: "awg", Version: 1}
	if err := g.Ensure(t.Context(), "create", p); err != nil {
		t.Fatal(err)
	}
	conf, err := g.Export(t.Context(), p)
	if err != nil || !bytes.Contains(conf, []byte("AllowedIPs = 10.77.0.0/24, 198.51.100.0/24\n")) {
		t.Fatal("missing route", err)
	}
}

func TestExportedFullTunnel(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	base := Config{Owner: "b", ServerPublic: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), Endpoint: netip.MustParseAddrPort("192.0.2.1:51820"), Pool: netip.MustParsePrefix("10.77.0.0/24"), FullTunnel: true}
	d := &testDevice{peers: map[string]string{}}
	g, err := Open(filepath.Join(t.TempDir(), "gate.db"), key, base, d)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	p := profiles.Profile{ID: "a", OwnerID: "b", Protocol: "awg", Version: 1}
	if err := g.Ensure(t.Context(), "create", p); err != nil {
		t.Fatal(err)
	}
	conf, err := g.Export(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(conf, []byte("AllowedIPs = 0.0.0.0/0\n")) || !bytes.Contains(conf, []byte("DNS = 1.1.1.1, 1.0.0.1\n")) {
		t.Fatalf("missing full tunnel export: %s", conf)
	}
	base.Route = netip.MustParsePrefix("198.51.100.0/24")
	if g2, err := Open(filepath.Join(t.TempDir(), "gate2.db"), key, base, d); err == nil {
		g2.Close()
		t.Fatal("accepted full tunnel with route")
	}
}

func TestDirectRouteSelection(t *testing.T) {
	ctx := t.Context()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Owner: "b", ServerPublic: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), Endpoint: netip.MustParseAddrPort("192.0.2.1:51820"), Pool: netip.MustParsePrefix("10.77.0.0/24"), FullTunnel: true}
	d := &testDevice{peers: map[string]string{}}
	g, err := Open(filepath.Join(t.TempDir(), "gate.db"), key, cfg, d)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	direct := profiles.Profile{ID: "direct", OwnerID: "b", Protocol: "awg", Route: "Direct", Version: 1}
	hop := profiles.Profile{ID: "hop", OwnerID: "b", Protocol: "awg", Route: "Double Hop", Version: 1}
	if err := g.Ensure(ctx, "create-direct", direct); err != nil {
		t.Fatal(err)
	}
	if err := g.Ensure(ctx, "create-hop", hop); err != nil {
		t.Fatal(err)
	}
	if len(d.direct) != 1 || d.direct[0] != "10.77.0.2" {
		t.Fatalf("direct set = %v", d.direct)
	}
	conf, err := g.Export(ctx, direct)
	if err != nil || !bytes.Contains(conf, []byte("DNS = 1.1.1.1, 1.0.0.1\n")) {
		t.Fatalf("default DNS export failed: %v %s", err, conf)
	}
	cfg.DNS = "10.77.0.1"
	g.Close()
	d2 := &testDevice{peers: map[string]string{}}
	g2, err := Open(filepath.Join(t.TempDir(), "gate2.db"), key, cfg, d2)
	if err != nil {
		t.Fatal(err)
	}
	defer g2.Close()
	if err := g2.Ensure(ctx, "create-direct", direct); err != nil {
		t.Fatal(err)
	}
	conf, err = g2.Export(ctx, direct)
	if err != nil || !bytes.Contains(conf, []byte("DNS = 10.77.0.1\n")) {
		t.Fatalf("configured DNS export failed: %v %s", err, conf)
	}
	revoked := direct
	revoked.Version = 2
	revoked.Revoked = true
	if err := g2.Ensure(ctx, "revoke-direct", revoked); err != nil {
		t.Fatal(err)
	}
	if len(d2.direct) != 0 {
		t.Fatalf("direct set after revoke = %v", d2.direct)
	}
}

func TestRecoverRejectsMisboundRows(t *testing.T) {
	ctx := t.Context()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Owner: "b", ServerPublic: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), Endpoint: netip.MustParseAddrPort("192.0.2.1:51820"), Pool: netip.MustParsePrefix("10.77.0.0/24"), FullTunnel: true}
	d := &testDevice{peers: map[string]string{}}
	g, err := Open(filepath.Join(t.TempDir(), "gate.db"), key, cfg, d)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	p := profiles.Profile{ID: "a", OwnerID: "b", Protocol: "awg", Version: 1}
	if err := g.Ensure(ctx, "create", p); err != nil {
		t.Fatal(err)
	}
	clear(d.peers)
	for _, sql := range []string{"UPDATE clients SET id='other'", "UPDATE clients SET id='a',slot=9", "UPDATE clients SET slot=2,data=json_set(data,'$.Public','invalid')"} {
		if _, err := g.db.Exec(sql); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(g.Recover(ctx), ErrState) || len(d.peers) != 0 {
			t.Fatal("restored inconsistent intent")
		}
	}
}

func TestForeignPeerCannotDelayManagedRevocation(t *testing.T) {
	ctx := t.Context()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Owner: "b", ServerPublic: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), Endpoint: netip.MustParseAddrPort("192.0.2.1:51820"), Pool: netip.MustParsePrefix("10.77.0.0/24"), FullTunnel: true}
	d := &testDevice{peers: map[string]string{}}
	g, err := Open(filepath.Join(t.TempDir(), "gate.db"), key, cfg, d)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	p := profiles.Profile{ID: "a", OwnerID: "b", Protocol: "awg", Version: 1}
	if err := g.Ensure(ctx, "create", p); err != nil {
		t.Fatal(err)
	}
	d.peers["foreign"] = "10.77.0.50/32"
	p.Version = 2
	p.Revoked = true
	if err := g.Ensure(ctx, "revoke", p); !errors.Is(err, ErrDevice) {
		t.Fatal("expected drift", err)
	}
	if len(d.peers) != 1 || d.peers["foreign"] != "10.77.0.50/32" {
		t.Fatal("incorrect peer removal")
	}
	delete(d.peers, "foreign")
	if err := g.Recover(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRotateInterruptedAfterRemoval(t *testing.T) {
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "runtime.db")
	key := make([]byte, 32)
	_, err := rand.Read(key)
	check(err)
	cfg := Config{Owner: "b", ServerPublic: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)), Endpoint: netip.MustParseAddrPort("192.0.2.1:51820"), Pool: netip.MustParsePrefix("10.77.0.0/24")}
	d := &testDevice{peers: map[string]string{}}
	g, err := Open(path, key, cfg, d)
	check(err)
	a := profiles.Profile{ID: "a", OwnerID: "b", Protocol: "awg", Version: 1}
	b := a
	b.ID = "bob"
	check(g.Ensure(ctx, "a", a))
	old, err := g.load(ctx, a.ID)
	check(err)
	check(g.Ensure(ctx, "bob", b))
	bob, err := g.load(ctx, b.ID)
	check(err)
	next := a
	next.Version, next.RotatedAt = 2, 2
	d.loseReply = true
	if err = g.Ensure(ctx, "rotate", next); !errors.Is(err, ErrDevice) {
		t.Fatalf("expected interrupted removal: %v", err)
	}
	if len(d.peers) != 1 || d.peers[bob.Public] != bob.Addr {
		t.Fatal("old peer remained or Bob affected")
	}
	if _, err = g.Export(ctx, a); err == nil {
		t.Fatal("exported previous key")
	}
	check(g.Close())
	g, err = Open(path, key, cfg, d)
	check(err)
	defer g.Close()
	check(g.Recover(ctx))
	fresh, err := g.load(ctx, a.ID)
	check(err)
	if fresh.Public == old.Public || fresh.Addr != old.Addr || d.peers[fresh.Public] != old.Addr {
		t.Fatal("incorrect replacement")
	}
	conf, err := g.Export(ctx, next)
	check(err)
	writes := d.writes
	check(g.Ensure(ctx, "rotate", next))
	retry, err := g.Export(ctx, next)
	check(err)
	if !bytes.Equal(conf, retry) || d.writes != writes {
		t.Fatal("non-idempotent rotation")
	}
	d.peers[old.Public] = old.Addr
	check(g.Recover(ctx))
	if len(d.peers) != 2 || d.peers[bob.Public] != bob.Addr || d.peers[fresh.Public] != old.Addr {
		t.Fatal("retired key restored")
	}
	revoked := next
	revoked.Version, revoked.Revoked = 3, true
	check(g.Ensure(ctx, "revoke", revoked))
	if len(d.peers) != 1 || d.peers[bob.Public] != bob.Addr {
		t.Fatal("failed selective revocation")
	}
}

func TestBlockUnblockRemovesAndRestoresPeer(t *testing.T) {
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	key := make([]byte, 32)
	_, e := rand.Read(key)
	check(e)
	cfg := Config{Owner: "b", ServerPublic: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)), Endpoint: netip.MustParseAddrPort("192.0.2.1:51820"), Pool: netip.MustParsePrefix("10.77.0.0/24")}
	d := &testDevice{peers: map[string]string{}}
	g, e := Open(filepath.Join(t.TempDir(), "runtime.db"), key, cfg, d)
	check(e)
	defer g.Close()
	p := profiles.Profile{ID: "a", OwnerID: "b", Protocol: "awg", Version: 1}
	check(g.Ensure(ctx, "create", p))
	if len(d.peers) != 1 {
		t.Fatal("create did not add peer")
	}
	blocked := p
	blocked.Version, blocked.Blocked = 2, true
	check(g.Ensure(ctx, "block", blocked))
	if len(d.peers) != 0 {
		t.Fatal("blocked peer still active")
	}
	if observed, err := g.Observe(ctx, p.ID); err != nil || *observed != blocked {
		t.Fatalf("observe blocked: %+v %v", observed, err)
	}
	if _, err := g.Export(ctx, blocked); err == nil {
		t.Fatal("blocked profile exported")
	}
	unblocked := blocked
	unblocked.Version, unblocked.Blocked = 3, false
	check(g.Ensure(ctx, "unblock", unblocked))
	if len(d.peers) != 1 {
		t.Fatal("unblock did not restore peer")
	}
	if _, err := g.Export(ctx, unblocked); err != nil {
		t.Fatalf("unblocked export: %v", err)
	}
}
