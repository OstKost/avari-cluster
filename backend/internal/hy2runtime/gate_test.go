package hy2runtime

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
	"github.com/apernet/hysteria/core/v2/client"
	hyerrors "github.com/apernet/hysteria/core/v2/errors"
)

func TestHy2Lifecycle(t *testing.T) {
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	priv, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	check(e)
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"hy2.test"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, cert, cert, priv.Public(), priv)
	check(e)
	leaf, e := x509.ParseCertificate(der)
	check(e)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	tcp, e := net.Listen("tcp", "127.0.0.1:0")
	check(e)
	defer tcp.Close()
	go func() {
		for {
			c, e := tcp.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	udp, e := net.ListenPacket("udp", "127.0.0.1:0")
	check(e)
	defer udp.Close()
	go func() {
		b := make([]byte, 1024)
		for {
			n, addr, e := udp.ReadFrom(b)
			if e != nil {
				return
			}
			udp.WriteTo(b[:n], addr)
		}
	}()
	reservation, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	check(e)
	addr := reservation.LocalAddr().(*net.UDPAddr).AddrPort()
	check(reservation.Close())
	cfg := Config{Owner: "b", Listen: addr, Endpoint: addr, Certificate: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}, ServerName: "hy2.test", Routes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}
	key := make([]byte, 32)
	_, e = rand.Read(key)
	check(e)
	path := filepath.Join(t.TempDir(), "hy2.db")
	var g interface {
		Ensure(context.Context, string, profiles.Profile) error
		Observe(context.Context, string) (*profiles.Profile, error)
		Export(context.Context, profiles.Profile) ([]byte, error)
	}
	vm := os.Getenv("AVARI_HY2_VM")
	var local *Gate
	if vm != "" {
		addr = netip.MustParseAddrPort("127.0.0.1:24443")
		ca, e := os.ReadFile(filepath.Join(vm, "cert.pem"))
		check(e)
		pool = x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			t.Fatal("missing CA")
		}
		remote := runtimeport.NewClient(filepath.Join(vm, "runtime.sock"))
		caps, e := remote.Capabilities(ctx)
		check(e)
		if len(caps.Protocols) != 1 || caps.Protocols[0] != "hy2" || !caps.Export {
			t.Fatal("wrong capabilities")
		}
		g = remote
	} else {
		local, e = Open(path, key, cfg)
		check(e)
		contender := cfg
		contender.Listen = netip.MustParseAddrPort("127.0.0.1:0")
		if other, err := Open(path, key, contender); err == nil {
			other.Close()
			t.Fatal("second writer accepted")
		}
		defer func() {
			if local != nil {
				local.Close()
			}
		}()
		g = local
	}
	a := profiles.Profile{ID: "a", OwnerID: "b", Protocol: "hy2", Version: 1}
	b := a
	b.ID = "b"
	apply := func(op string, p profiles.Profile) {
		t.Helper()
		check(g.Ensure(ctx, "lifecycle-"+op, p))
		observed, e := g.Observe(ctx, p.ID)
		check(e)
		if observed == nil || *observed != p {
			t.Fatal("state mismatch")
		}
	}
	apply("initial", a)
	if err := g.Ensure(ctx, "lifecycle-initial", b); !errors.Is(err, profiles.ErrOperationIDReuse) {
		t.Fatal("operation ID reused on another profile")
	}
	if got, err := g.Observe(ctx, b.ID); err != nil || got != nil {
		t.Fatal("partial state after ID conflict")
	}
	apply("second", b)
	export := func(p profiles.Profile) []byte { t.Helper(); raw, e := g.Export(ctx, p); check(e); return raw }
	first, second := export(a), export(b)
	skipped := a
	skipped.Version, skipped.RotatedAt = 3, 3
	if err := g.Ensure(ctx, "skipped", skipped); err == nil || !bytes.Equal(first, export(a)) {
		t.Fatal("skipped rotation")
	}
	if vm == "" {
		altered := cfg
		altered.Routes = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
		check(local.Close())
		local = nil
		if other, err := Open(path, key, altered); err == nil {
			other.Close()
			t.Fatal("changed route policy accepted without reconfiguration")
		}
		local, e = Open(path, key, cfg)
		check(e)
		g = local
	}
	connect := func(raw []byte, wrongName, allow bool) client.Client {
		t.Helper()
		var config struct {
			Auth, Server string
			TLS          struct{ SNI string }
		}
		check(json.Unmarshal(raw, &config))
		if config.Server != addr.String() || config.Auth == "" || config.TLS.SNI != "hy2.test" {
			t.Fatal("invalid configuration")
		}
		if wrongName {
			config.TLS.SNI = "wrong.test"
		}
		if vm == "" {
			db, e := os.ReadFile(path)
			check(e)
			if bytes.Contains(db, []byte(config.Auth)) || bytes.Contains(db, key) {
				t.Fatal("plaintext in database")
			}
		}
		c, _, e := client.NewClient(&client.Config{Auth: config.Auth, ServerAddr: net.UDPAddrFromAddrPort(addr), TLSConfig: client.TLSConfig{ServerName: config.TLS.SNI, RootCAs: pool}})
		if !allow && !wrongName {
			var denied hyerrors.AuthError
			if !errors.As(e, &denied) {
				t.Fatalf("expected Hy2 authentication rejection, got %T", e)
			}
		}
		if (e == nil) != allow {
			t.Fatalf("unexpected authentication result: %v", e)
		}
		if c != nil {
			t.Cleanup(func() { c.Close() })
		}
		return c
	}
	stream := func(c client.Client) net.Conn {
		t.Helper()
		conn, e := c.TCP(tcp.Addr().String())
		check(e)
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	echo := func(c net.Conn) bool {
		c.SetDeadline(time.Now().Add(2 * time.Second))
		if _, e := c.Write([]byte("test")); e != nil {
			return false
		}
		var got [4]byte
		_, e := io.ReadFull(c, got[:])
		return e == nil && string(got[:]) == "test"
	}
	connect(first, true, false)
	alice, bob := connect(first, false, true), connect(second, false, true)
	if c, err := alice.TCP("192.0.2.1:443"); err == nil {
		c.Close()
		t.Fatal("destination outside configured routes accepted")
	}
	one, two := stream(alice), stream(bob)
	if !echo(one) || !echo(two) {
		t.Fatal("TCP echo failed")
	}
	packets, e := alice.UDP()
	check(e)
	defer packets.Close()
	check(packets.Send([]byte("ping"), udp.LocalAddr().String()))
	result := make(chan bool, 1)
	go func() { data, _, e := packets.Receive(); result <- e == nil && string(data) == "ping" }()
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("UDP echo mismatch")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("UDP timeout")
	}
	a.Version = 2
	a.RotatedAt = 2
	apply("rotate", a)
	updated := export(a)
	apply("rotate", a)
	if !bytes.Equal(updated, export(a)) || bytes.Equal(first, updated) || echo(one) || !echo(two) {
		t.Fatal("rotation isolation failed")
	}
	connect(first, false, false)
	active := stream(connect(updated, false, true))
	if !echo(active) {
		t.Fatal("rotated credential failed")
	}
	var old record
	if local != nil {
		old, e = local.load(ctx, a.ID)
		check(e)
	}
	a.Version++
	a.Revoked = true
	apply("revoke", a)
	if local != nil {
		// Simulate a durable commit with the previous generation still active.
		local.apply(old)
		check(local.Ensure(ctx, "lifecycle-revoke", a))
		if ok, _ := local.access.Authenticate(nil, old.Token, 0); ok {
			t.Fatal("replayed revoke left live credential")
		}
	}
	if _, err := g.Export(ctx, a); err == nil {
		t.Fatal("revoked export")
	}
	if echo(active) || !echo(two) {
		t.Fatal("revoke isolation failed")
	}
	if vm != "" {
		trigger := filepath.Join(vm, "events", "restart")
		check(os.WriteFile(trigger, nil, 0600))
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			if _, e := os.Stat(trigger + ".ok"); e == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("runtime restart timed out")
			}
		}
	} else {
		check(local.Close())
		if other, err := Open(path, make([]byte, 32), cfg); err == nil {
			other.Close()
			t.Fatal("wrong key accepted")
		}
		local, e = Open(path, key, cfg)
		check(e)
		g = local
	}
	// A replay could repair stale state and mask a failed recovery.
	connect(first, false, false)
	connect(updated, false, false)
	apply("revoke", a)
	connect(updated, false, false)
	if !bytes.Equal(second, export(b)) || !echo(stream(connect(second, false, true))) {
		t.Fatal("restart recovery failed")
	}
}
