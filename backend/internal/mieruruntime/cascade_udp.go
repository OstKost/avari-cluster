package mieruruntime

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
)

type udpPacket struct {
	data []byte
	addr string
}

type hybridUDP struct {
	mu     sync.Mutex
	router cascaderuntime.Router
	direct *net.UDPConn
	exit   map[string]cascaderuntime.UDPConn
	ch     chan udpPacket
	closed chan struct{}
	once   sync.Once
}

func newHybridUDP(router cascaderuntime.Router) (*hybridUDP, error) {
	direct, err := net.ListenUDP("udp", nil)
	if err != nil {
		return nil, err
	}
	h := &hybridUDP{router: router, direct: direct, exit: map[string]cascaderuntime.UDPConn{}, ch: make(chan udpPacket, 64), closed: make(chan struct{})}
	go h.readDirect()
	return h, nil
}

func (h *hybridUDP) LocalAddr() string { return h.direct.LocalAddr().String() }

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
	if h.router.Route(host, uint16(portNum), "udp") == cascade.Direct {
		targetHost := host
		if net.ParseIP(host) == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			resolved, err := h.router.ResolveHost(ctx, host)
			cancel()
			if err != nil {
				return 0, err
			}
			targetHost = resolved
		}
		udp, err := net.ResolveUDPAddr("udp", net.JoinHostPort(targetHost, portText))
		if err != nil {
			return 0, err
		}
		return h.direct.WriteToUDP(data, udp)
	}
	h.mu.Lock()
	conn := h.exit[addr]
	h.mu.Unlock()
	if conn == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		created, err := h.router.DialExitUDP(ctx, host, uint16(portNum))
		cancel()
		if err != nil {
			return 0, err
		}
		h.mu.Lock()
		if h.exit == nil {
			h.mu.Unlock()
			created.Close()
			return 0, errors.New("closed")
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

func (h *hybridUDP) Close() error {
	h.once.Do(func() {
		close(h.closed)
		h.mu.Lock()
		_ = h.direct.Close()
		for _, c := range h.exit {
			_ = c.Close()
		}
		h.exit = nil
		h.mu.Unlock()
	})
	return nil
}
