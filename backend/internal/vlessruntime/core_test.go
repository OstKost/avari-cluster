package vlessruntime

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"github.com/OstKost/avari-cluster/backend/internal/lab/xraytest"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"

	"testing"
	"time"

	"github.com/xtls/xray-core/common/protocol"
	xproxy "github.com/xtls/xray-core/proxy"
	"golang.org/x/net/proxy"
)

func coreConfig(t *testing.T) Config {
	fallback := httptest.NewUnstartedServer(http.NotFoundHandler())
	fallback.EnableHTTP2 = true
	fallback.StartTLS()
	t.Cleanup(fallback.Close)
	key, e := ecdh.X25519().GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	c := Config{Listen: xraytest.Loopback(t), Target: fallback.Listener.Addr().(*net.TCPAddr).AddrPort(), PrivateKey: key, Routes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, Reality: validRealityForTest(t)}
	c.Reality.Endpoint = c.Listen
	c.Reality.PublicKey = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	return c
}

func TestCoreAccounts(t *testing.T) {
	c := coreConfig(t)
	s, e := openCore(c)
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	id := randomUUIDv4(t)
	if e = s.replace("alpha", id); e != nil || !s.matches("alpha", id) {
		t.Fatal("issue failed", e)
	}
	if s.replace("beta", id) == nil || !s.matches("alpha", id) {
		t.Fatal("duplicate account disturbed original")
	}
	if s.replace("alpha", "invalid") == nil || !s.matches("alpha", id) {
		t.Fatal("invalid update disturbed original")
	}
	if e = s.replace("alpha", ""); e != nil || !s.matches("alpha", "") {
		t.Fatal("remove failed", e)
	}
}

func TestXraySessions(t *testing.T) {
	path := os.Getenv("AVARI_TEST_XRAY")
	if path == "" {
		t.Skip("set AVARI_TEST_XRAY")
	}
	c := coreConfig(t)
	s, e := openCore(c)
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	go func() {
		for {
			conn, e := listener.Accept()
			if e != nil {
				return
			}
			go func() { defer conn.Close(); io.Copy(conn, conn) }()
		}
	}()
	connect := func(id string) net.Conn {
		socks := clientProxy(t, path, c, id)
		dial, e := proxy.SOCKS5("tcp", socks.String(), nil, &net.Dialer{Timeout: time.Second})
		if e != nil {
			t.Fatal(e)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		conn, e := dial.(proxy.ContextDialer).DialContext(ctx, "tcp", listener.Addr().String())
		if e != nil {
			return nil
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	echo := func(conn net.Conn, timeout time.Duration) bool {
		if conn == nil {
			return false
		}
		conn.SetDeadline(time.Now().Add(timeout))
		if _, e := conn.Write([]byte("ping")); e != nil {
			return false
		}
		var b [4]byte
		_, e := io.ReadFull(conn, b[:])
		return e == nil && string(b[:]) == "ping"
	}
	closed := func(conn net.Conn) bool {
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		var b [1]byte
		n, e := conn.Read(b[:])
		if n == 0 && xraytest.PeerClosed(e) {
			return true
		}
		t.Errorf("expected session shutdown, read %d bytes: %v", n, e)
		return false
	}
	denied := func(id string) bool {
		conn := connect(id)
		if conn == nil {
			return false
		}
		conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
		if _, err := io.WriteString(conn, "ping"); err != nil {
			return false
		}
		return closed(conn)
	}
	a, b, next := randomUUIDv4(t), randomUUIDv4(t), randomUUIDv4(t)
	if s.replace("a", a) != nil || s.replace("b", b) != nil {
		t.Fatal("issue")
	}
	// Send application data before starting the next client. A SOCKS
	// CONNECT reply alone does not establish a VLESS stream.
	// REALITY may wait in 5s intervals for the initial target probe.
	// Allow that only for setup; retain strict post-mutation deadlines.
	const setup = 12 * time.Second
	const steady = 4 * time.Second
	first := connect(a)
	if !echo(first, setup) {
		t.Fatal("initial A echo")
	}
	control := connect(b)
	if !echo(control, setup) {
		t.Fatal("initial B echo")
	}
	if !echo(first, steady) {
		t.Fatal("A lost when opening B")
	}
	if s.replace("a", next) != nil || !closed(first) || !denied(a) || !echo(control, steady) {
		t.Fatal("rotation isolation")
	}
	rotated := connect(next)
	if !echo(rotated, steady) {
		t.Fatal("rotated credential failed")
	}
	if s.replace("a", "") != nil || !closed(rotated) || !denied(next) || !echo(control, steady) {
		t.Fatal("revocation isolation")
	}
}

type failedAdd struct{ xproxy.UserManager }

func (failedAdd) AddUser(context.Context, *protocol.MemoryUser) error { return errCore }

func TestInterruptedRotationFailsClosed(t *testing.T) {
	c := coreConfig(t)
	s, e := openCore(c)
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	id := randomUUIDv4(t)
	if e = s.replace("alpha", id); e != nil {
		t.Fatal(e)
	}
	s.users = failedAdd{s.users}
	if !errors.Is(s.replace("alpha", randomUUIDv4(t)), errCore) {
		t.Fatal("failed rotation confirmed")
	}
	if s.matches("alpha", "") || s.matches("alpha", id) || s.replace("alpha", "") == nil {
		t.Fatal("uncertain state confirmed")
	}
	fresh, e := openCore(c)
	if e != nil {
		t.Fatal("failed to release inbound", e)
	}
	defer fresh.close()
	if !fresh.matches("alpha", "") {
		t.Fatal("retired credential restored")
	}
}
