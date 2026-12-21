package hy2runtime

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
	"github.com/OstKost/avari-cluster/backend/internal/cascaderuntime"
	"github.com/apernet/hysteria/core/v2/server"
)

type udpPacket struct {
	data []byte
	addr string
}

type hybridUDP struct {
	mu     sync.Mutex
	auth   *access
	id     string
	direct *net.UDPConn
	exit   map[string]cascaderuntime.UDPConn
	ch     chan udpPacket
	closed chan struct{}
	once   sync.Once
}

type hybridNetConn struct{ *hybridUDP }

func (c *hybridNetConn) Read([]byte) (int, error)         { return 0, errors.New("read unsupported") }
func (c *hybridNetConn) Write(b []byte) (int, error)      { return len(b), nil }
func (c *hybridNetConn) LocalAddr() net.Addr              { return c.direct.LocalAddr() }
func (c *hybridNetConn) RemoteAddr() net.Addr             { return c.direct.LocalAddr() }
func (c *hybridNetConn) SetDeadline(time.Time) error      { return nil }
func (c *hybridNetConn) SetReadDeadline(time.Time) error  { return nil }
func (c *hybridNetConn) SetWriteDeadline(time.Time) error { return nil }
func (c *hybridNetConn) Close() error                     { c.hybridClose(); return nil }

func (h *hybridUDP) hybridClose() {
	h.once.Do(func() {
		close(h.closed)
		h.mu.Lock()
		if h.direct != nil {
			_ = h.direct.Close()
		}
		for _, c := range h.exit {
			_ = c.Close()
		}
		h.exit = nil
		h.mu.Unlock()
	})
}

func newHybridUDP(auth *access, id string) (server.UDPConn, error) {
	direct, err := net.ListenUDP("udp", nil)
	if err != nil {
		return nil, denied
	}
	h := &hybridUDP{auth: auth, id: id, direct: direct, exit: map[string]cascaderuntime.UDPConn{}, ch: make(chan udpPacket, 64), closed: make(chan struct{})}
	f, err := auth.track(id, &hybridNetConn{h})
	if err != nil {
		direct.Close()
		return nil, err
	}
	go h.readDirect()
	return &cascadeUDPFlow{flow: f, hybrid: h}, nil
}

func (h *hybridUDP) readDirect() {
	buf := make([]byte, 65535)
	for {
		n, addr, err := h.direct.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		pkt := udpPacket{data: append([]byte(nil), buf[:n]...), addr: netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port()).String()}
		select {
		case h.ch <- pkt:
		case <-h.closed:
			return
		}
	}
}

func (h *hybridUDP) readExit(conn cascaderuntime.UDPConn) {
	buf := make([]byte, 65535)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		pkt := udpPacket{data: append([]byte(nil), buf[:n]...), addr: addr}
		select {
		case h.ch <- pkt:
		case <-h.closed:
			return
		}
	}
}

func (h *hybridUDP) WriteTo(data []byte, addr string) (int, error) {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, err
	}
	portNum, err := strconv.Atoi(portText)
	if err != nil || portNum < 1 || portNum > 65535 {
		return 0, err
	}
	action := h.auth.router.Route(host, uint16(portNum), "udp")
	if action == cascade.Direct {
		targetHost := host
		if ip := net.ParseIP(host); ip == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			resolved, err := h.auth.router.ResolveHost(ctx, host)
			cancel()
			if err != nil {
				return 0, err
			}
			targetHost = resolved
		}
		if !h.auth.allowedDirect(targetHost) {
			return 0, denied
		}
		target, err := net.ResolveUDPAddr("udp", net.JoinHostPort(targetHost, portText))
		if err != nil {
			return 0, err
		}
		return h.direct.WriteToUDP(data, target)
	}
	h.mu.Lock()
	conn := h.exit[addr]
	h.mu.Unlock()
	if conn == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		created, err := h.auth.router.DialExitUDP(ctx, host, uint16(portNum))
		cancel()
		if err != nil {
			return 0, err
		}
		h.mu.Lock()
		if h.exit == nil {
			h.mu.Unlock()
			created.Close()
			return 0, denied
		}
		if existing := h.exit[addr]; existing != nil {
			h.mu.Unlock()
			created.Close()
			conn = existing
		} else {
			h.exit[addr] = created
			h.mu.Unlock()
			conn = created
			go h.readExit(conn)
		}
	}
	return conn.WriteTo(data, addr)
}

func (h *hybridUDP) ReadFrom(buf []byte) (int, string, error) {
	select {
	case pkt := <-h.ch:
		n := copy(buf, pkt.data)
		return n, pkt.addr, nil
	case <-h.closed:
		return 0, "", errors.New("closed")
	}
}

type cascadeUDPFlow struct {
	flow   *flow
	hybrid *hybridUDP
}

func (c *cascadeUDPFlow) ReadFrom(buf []byte) (int, string, error) { return c.hybrid.ReadFrom(buf) }
func (c *cascadeUDPFlow) WriteTo(data []byte, addr string) (int, error) {
	return c.hybrid.WriteTo(data, addr)
}
func (c *cascadeUDPFlow) Close() error { return c.flow.Close() }
