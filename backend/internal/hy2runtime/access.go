package hy2runtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
	"github.com/OstKost/avari-cluster/backend/internal/cascaderuntime"
	"github.com/apernet/hysteria/core/v2/server"
)

var denied = errors.New("access denied")

// The auth ID is an ephemeral activation, not a credential or profile ID.
// Re-enabling a profile never reauthorizes its old QUIC sessions.
type access struct {
	mu       sync.RWMutex
	routes   []netip.Prefix
	tokens   map[[32]byte]string
	sessions map[string]map[*flow]struct{}
	router   cascaderuntime.Router
}

func (a *access) enable(token string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	id := rand.Text()
	a.tokens[sha256.Sum256([]byte(token))] = id
	a.sessions[id] = make(map[*flow]struct{})
	return id
}
func (a *access) disable(id string) {
	a.mu.Lock()
	flows := a.sessions[id]
	delete(a.sessions, id)
	for digest, active := range a.tokens {
		if active == id {
			delete(a.tokens, digest)
		}
	}
	a.mu.Unlock()
	for f := range flows {
		f.Conn.Close()
	}
}
func (a *access) Authenticate(_ net.Addr, token string, _ uint64) (bool, string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	id, ok := a.tokens[sha256.Sum256([]byte(token))]
	return ok, id
}
func (a *access) live(id string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.sessions[id] != nil
}
func (a *access) LogTraffic(id string, _, _ uint64) bool           { return a.live(id) }
func (a *access) LogOnlineState(string, bool)                      {}
func (a *access) TraceStream(server.HyStream, *server.StreamStats) {}
func (a *access) UntraceStream(server.HyStream)                    {}

type flow struct {
	net.Conn
	auth *access
	id   string
}

func (f *flow) Close() error {
	f.auth.mu.Lock()
	delete(f.auth.sessions[f.id], f)
	f.auth.mu.Unlock()
	return f.Conn.Close()
}
func (a *access) track(id string, c net.Conn) (*flow, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sessions[id] == nil {
		c.Close()
		return nil, denied
	}
	f := &flow{c, a, id}
	a.sessions[id][f] = struct{}{}
	return f, nil
}
func (a *access) allowedDirect(host string) bool {
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return false
	}
	ip := addr.Unmap()
	if ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLoopback() {
		return false
	}
	for _, route := range a.routes {
		if route.Contains(ip) {
			return true
		}
	}
	return false
}

func (a *access) target(id, addr string) (netip.AddrPort, error) {
	if !a.live(id) {
		return netip.AddrPort{}, denied
	}
	host, port, e := net.SplitHostPort(addr)
	if e != nil || host == "" || port == "" {
		return netip.AddrPort{}, denied
	}
	p, e := netip.ParseAddrPort("127.0.0.1:" + port)
	if e != nil || p.Port() == 0 {
		return netip.AddrPort{}, denied
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil {
		return netip.AddrPort{}, denied
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
			continue
		}
		for _, route := range a.routes {
			if route.Contains(ip) {
				return netip.AddrPortFrom(ip, p.Port()), nil
			}
		}
	}
	return netip.AddrPort{}, denied
}
func (a *access) TCP(info *server.RequestInfo, addr string) (net.Conn, error) {
	if !a.live(info.AuthID) {
		return nil, denied
	}
	if a.router != nil {
		host, portText, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, denied
		}
		portNum, err := strconv.Atoi(portText)
		if err != nil || portNum < 1 || portNum > 65535 {
			return nil, denied
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if a.router.Route(host, uint16(portNum), "tcp") == cascade.Cascade {
			conn, err := a.router.DialExitTCP(ctx, host, uint16(portNum))
			if err != nil {
				return nil, denied
			}
			return a.track(info.AuthID, conn)
		}
		resolved, err := a.router.ResolveHost(ctx, host)
		if err != nil || !a.allowedDirect(resolved) {
			return nil, denied
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(resolved, portText), 5*time.Second)
		if err != nil {
			return nil, denied
		}
		return a.track(info.AuthID, conn)
	}
	target, e := a.target(info.AuthID, addr)
	if e != nil {
		return nil, e
	}
	conn, e := net.DialTimeout("tcp", target.String(), 5*time.Second)
	if e != nil {
		return nil, denied
	}
	return a.track(info.AuthID, conn)
}
func (a *access) CheckUDP(info *server.RequestInfo, _ string) error {
	if !a.live(info.AuthID) {
		return denied
	}
	return nil
}
func (a *access) UDP(info *server.RequestInfo, _ string) (server.UDPConn, error) {
	if !a.live(info.AuthID) {
		return nil, denied
	}
	if a.router != nil {
		return newHybridUDP(a, info.AuthID)
	}
	conn, e := net.ListenUDP("udp", nil)
	if e != nil {
		return nil, denied
	}
	f, e := a.track(info.AuthID, conn)
	if e != nil {
		return nil, e
	}
	return &udpFlow{f, conn}, nil
}

type udpFlow struct {
	*flow
	socket *net.UDPConn
}

func (u *udpFlow) WriteTo(data []byte, addr string) (int, error) {
	target, e := u.auth.target(u.id, addr)
	if e != nil {
		return 0, e
	}
	return u.socket.WriteToUDPAddrPort(data, target)
}
func (u *udpFlow) ReadFrom(data []byte) (int, string, error) {
	n, addr, e := u.socket.ReadFromUDPAddrPort(data)
	if e != nil {
		return 0, "", e
	}
	return n, netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port()).String(), nil
}
