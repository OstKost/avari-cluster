package awgruntime

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type testDevice struct {
	peers     map[string]string
	writes    int
	loseReply bool
	peerErr   error
}

func (d *testDevice) Peers(context.Context) (map[string]string, error) {
	if d.peerErr != nil {
		return nil, d.peerErr
	}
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
	next.RotatedAt = 2
	if !errors.Is(g.Ensure(ctx, "first", next), profiles.ErrOperationIDReuse) {
		t.Fatal("operation ID reused")
	}
	d.loseReply = true
	if g.Ensure(ctx, "rotate", next) == nil {
		t.Fatal("lost remove reply")
	}
	if _, err := g.Export(ctx, p); err == nil {
		t.Fatal("old profile retained")
	}
	check(g.Recover(ctx))
	updated, e := g.Export(ctx, next)
	check(e)
	if bytes.Equal(conf, updated) || len(d.peers) != 1 {
		t.Fatal("rotation failed")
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

func TestAWGUnknownPeerAndObservationFailure(t *testing.T) {
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	var fixture struct {
		Peers  map[string]string `json:"peers"`
		Writes int               `json:"writes"`
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "awg-direct-v1", "unknown-peer.json"))
	check(err)
	check(json.Unmarshal(raw, &fixture))
	key := make([]byte, 32)
	_, err = rand.Read(key)
	check(err)
	cfg := Config{Owner: "b", ServerPublic: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)), Endpoint: netip.MustParseAddrPort("192.0.2.1:51820"), Pool: netip.MustParsePrefix("10.77.0.0/24")}
	device := &testDevice{peers: maps.Clone(fixture.Peers)}
	gate, err := Open(filepath.Join(t.TempDir(), "runtime.db"), key, cfg, device)
	check(err)
	defer gate.Close()
	p := profiles.Profile{ID: "a", OwnerID: "b", Protocol: "awg", Version: 1}
	if err := gate.Ensure(ctx, "first", p); !errors.Is(err, ErrDevice) {
		t.Fatalf("unknown peer allowed Ensure: %v", err)
	}
	if device.writes != fixture.Writes || !reflect.DeepEqual(device.peers, fixture.Peers) {
		t.Fatalf("unknown peer was mutated: %+v", device)
	}
	if err := gate.Recover(ctx); !errors.Is(err, ErrDevice) || device.writes != fixture.Writes {
		t.Fatalf("unknown peer allowed recovery: %v", err)
	}
	if _, err := gate.Export(ctx, p); err == nil {
		t.Fatal("export succeeded with unknown peer")
	}

	device.peerErr = ErrDevice
	device.peers = map[string]string{}
	for _, call := range []func() error{
		func() error { return gate.Recover(ctx) },
		func() error { _, e := gate.Observe(ctx, p.ID); return e },
		func() error { _, e := gate.Export(ctx, p); return e },
		func() error { return gate.Ensure(ctx, "first", p) },
	} {
		if err := call(); err == nil {
			t.Fatal("observation failure treated as success or empty state")
		}
	}
	if device.writes != fixture.Writes {
		t.Fatalf("writes after observation failure = %d", device.writes)
	}
	device.peerErr = nil
	check(gate.Recover(ctx))
	if observed, err := gate.Observe(ctx, p.ID); err != nil || observed == nil || *observed != p {
		t.Fatalf("observe after recovery = %v, %v", observed, err)
	}
	check(gate.Ensure(ctx, "first", p))
	if device.writes != fixture.Writes+1 {
		t.Fatalf("recovery writes = %d", device.writes)
	}
}
