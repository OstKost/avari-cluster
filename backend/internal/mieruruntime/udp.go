package mieruruntime

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	api "github.com/enfein/mieru/v3/apis/common"
	"github.com/enfein/mieru/v3/apis/model"
)

func (tr *transport) allowedUDP(dst netip.AddrPort) bool {
	ip := dst.Addr().Unmap()
	if !dst.IsValid() || dst.Port() == 0 || ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return false
	}
	allowed := false
	for _, prefix := range tr.routes {
		if !prefix.Contains(ip) {
			continue
		}
		if ip.Is4() {
			raw := ip.As4()
			value := binary.BigEndian.Uint32(raw[:])
			if value == 0xffffffff {
				return false
			}
			if prefix.Bits() <= 30 {
				hosts := uint32(0xffffffff) >> prefix.Bits()
				if value&hosts == hosts {
					return false
				}
			}
		}
		allowed = true
	}
	return allowed
}

// One socket per authenticated association. Every datagram carries its own
// destination. Never resolve a name outside the configured routing policy.
type packetSocket interface {
	ReadFrom([]byte) (int, string, error)
	WriteTo([]byte, string) (int, error)
	Close() error
	LocalAddr() string
}

type localUDP struct{ *net.UDPConn }

func (u *localUDP) ReadFrom(b []byte) (int, string, error) {
	n, addr, err := u.UDPConn.ReadFromUDPAddrPort(b)
	if err != nil {
		return 0, "", err
	}
	return n, netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port()).String(), nil
}
func (u *localUDP) WriteTo(b []byte, addr string) (int, error) {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		return 0, err
	}
	return u.UDPConn.WriteToUDPAddrPort(b, ap)
}
func (u *localUDP) LocalAddr() string { return u.UDPConn.LocalAddr().String() }

func (tr *transport) serveUDP(c net.Conn, id string) {
	var socket packetSocket
	if tr.router != nil {
		hy, err := newHybridUDP(tr.router, tr.routes)
		if err != nil {
			return
		}
		socket = hy
	} else {
		raw, err := net.ListenUDP("udp", nil)
		if err != nil {
			return
		}
		// Kernel routes may be more specific than the configured allow list.
		sys, err := raw.SyscallConn()
		if err != nil {
			raw.Close()
			return
		}
		var optionErr error
		if err = sys.Control(func(fd uintptr) { optionErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_BROADCAST, 0) }); err != nil || optionErr != nil {
			raw.Close()
			return
		}
		socket = &localUDP{raw}
	}
	defer socket.Close()
	tr.mu.Lock()
	_, ok := tr.users[id]
	if ok {
		tr.flows[c] = id
	}
	tr.mu.Unlock()
	if !ok {
		return
	}
	defer func() { tr.mu.Lock(); delete(tr.flows, c); tr.mu.Unlock() }()
	host, portText, err := net.SplitHostPort(socket.LocalAddr())
	if err != nil {
		return
	}
	ip := net.ParseIP(host)
	var port int
	if _, err := fmt.Sscanf(portText, "%d", &port); err != nil {
		return
	}
	reply := model.Response{BindAddr: model.AddrSpec{IP: ip, Port: port}}
	if reply.WriteToSocks5(c) != nil {
		return
	}
	tunnel := api.NewUDPAssociateWrapper(api.NewPacketOverStreamTunnel(c))
	var mu sync.Mutex
	peers := make(map[string]time.Time)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer c.Close()
		buf := make([]byte, 65535)
		for {
			n, src, err := socket.ReadFrom(buf)
			if err != nil {
				return
			}
			mu.Lock()
			allowed := time.Now().Before(peers[src])
			mu.Unlock()
			if !allowed {
				continue
			}
			udp, err := net.ResolveUDPAddr("udp", src)
			if err != nil {
				continue
			}
			if _, err = tunnel.WriteTo(buf[:n], udp); err != nil {
				return
			}
		}
	}()
	defer func() { socket.Close(); c.Close(); <-done }()
	buf := make([]byte, 65535)
	for {
		n, addr, err := tunnel.ReadFrom(buf)
		if err != nil {
			return
		}
		udp, ok := addr.(*net.UDPAddr)
		if !ok {
			return
		}
		dst := netip.AddrPortFrom(udp.AddrPort().Addr().Unmap(), udp.AddrPort().Port())
		if tr.router == nil && !tr.allowedUDP(dst) {
			continue
		}
		now := time.Now()
		mu.Lock()
		if _, known := peers[dst.String()]; !known && len(peers) >= 256 {
			for peer, expiry := range peers {
				if !now.Before(expiry) {
					delete(peers, peer)
				}
			}
			if len(peers) >= 256 {
				mu.Unlock()
				continue
			}
		}
		peers[dst.String()] = now.Add(time.Minute)
		mu.Unlock()
		if _, err = socket.WriteTo(buf[:n], dst.String()); err != nil {
			return
		}
	}
}
