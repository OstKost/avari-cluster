package mieruruntime

import (
	"bytes"
	"context"
	"crypto/rand"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
	api "github.com/enfein/mieru/v3/apis/common"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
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
	var accepted atomic.Int32
	go func() {
		for {
			c, e := echo.Accept()
			if e != nil {
				return
			}
			accepted.Add(1)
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
	var datagrams net.PacketConn
	var retired [][]byte
	var baseline []byte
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
		if p.ID == a.ID {
			retired = append(retired, data)
		} else if baseline == nil {
			baseline = data
		} else if !bytes.Equal(baseline, data) {
			t.Fatal("control credential changed")
		}
		var profile pb.ClientProfile
		check(protojson.Unmarshal(data, &profile))
		cl := client.NewClient()
		check(cl.Store(&client.ClientConfig{Profile: &profile}))
		check(cl.Start())
		t.Cleanup(func() { cl.Stop() })
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		if p.ID == a.ID && p.Version == 1 {
			datagrams = probeDNS(t, cl)
		}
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
	check(datagrams.SetReadDeadline(time.Now().Add(3 * time.Second)))
	if _, _, err := datagrams.ReadFrom(make([]byte, 512)); err == nil {
		t.Fatal("UDP remained active")
	} else if n, ok := err.(net.Error); ok && n.Timeout() {
		t.Fatal("UDP association not closed")
	}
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
	// Mieru can silently drop unknown users. Check the destination and
	// live control on both sides of each attempt, not the dial timeout alone.
	for _, data := range retired {
		ping(dial(b))
		before := accepted.Load()
		var profile pb.ClientProfile
		check(protojson.Unmarshal(data, &profile))
		cl := client.NewClient()
		check(cl.Store(&client.ClientConfig{Profile: &profile}))
		check(cl.Start())
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		conn, err := cl.DialContext(ctx, echo.Addr())
		cancel()
		if conn != nil {
			conn.Close()
		}
		cl.Stop()
		// DialContext returns its underlying connection even on handshake failure.
		if err == nil || accepted.Load() != before {
			t.Fatal("retired credential established a stream or reached the destination")
		}
	}
	ping(dial(b))
	observed, e := g.Observe(t.Context(), a.ID)
	check(e)
	if observed == nil || *observed != a {
		t.Fatal("revoke not observed")
	}
	if _, err := g.Export(t.Context(), a); err == nil {
		t.Fatal("revoked export")
	}
}

// A synthetic DNS query and NXDOMAIN reply, with no external resolver.
func probeDNS(t *testing.T, cl client.Client) net.PacketConn {
	t.Helper()
	server, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	c, err := cl.DialContext(ctx, server.LocalAddr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	packets := api.NewUDPAssociateWrapper(api.NewPacketOverStreamTunnel(c))
	deadline := time.Now().Add(3 * time.Second)
	server.SetDeadline(deadline)
	packets.SetDeadline(deadline)
	query := []byte{1, 2, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 3, 'l', 'a', 'b', 4, 't', 'e', 's', 't', 0, 0, 1, 0, 1}
	if _, err = packets.WriteTo(query, server.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 512)
	n, peer, err := server.ReadFrom(buf)
	if err != nil || !bytes.Equal(query, buf[:n]) {
		t.Fatalf("DNS request: %v", err)
	}
	stranger, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer stranger.Close()
	if _, err = stranger.WriteTo([]byte("unsolicited"), peer); err != nil {
		t.Fatal(err)
	}
	query[2], query[3] = 0x81, 0x83
	if _, err = server.WriteTo(query, peer); err != nil {
		t.Fatal(err)
	}
	n, src, err := packets.ReadFrom(buf)
	if err != nil || src.String() != server.LocalAddr().String() || !bytes.Equal(query, buf[:n]) {
		t.Fatalf("DNS reply: %v", err)
	}
	return packets
}

func TestUDPRoutePolicy(t *testing.T) {
	tr := transport{routes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("fe80::/10"), netip.MustParsePrefix("224.0.0.0/4"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("255.255.255.255/32")}}
	for _, dst := range []string{"255.255.255.255:53", "192.0.2.255:53", "127.0.0.2:53", "127.0.0.1:0", "224.0.0.1:53", "[fe80::1]:53", "[::ffff:127.0.0.2]:53"} {
		if tr.allowedUDP(netip.MustParseAddrPort(dst)) {
			t.Fatal("unexpected route", dst)
		}
	}
	if !tr.allowedUDP(netip.MustParseAddrPort("127.0.0.1:53")) {
		t.Fatal("allowed route rejected")
	}
}
