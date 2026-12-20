package mieruruntime

import (
	"encoding/binary"
	"golang.org/x/sys/unix"
	"net"
	"net/netip"
	"sync"
	"time"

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
func (tr *transport) serveUDP(c net.Conn, id string) {
	socket, err := net.ListenUDP("udp", nil)
	if err != nil {
		return
	}
	defer socket.Close()
	// Kernel routes may be more specific than the configured allow list.
	raw, err := socket.SyscallConn()
	if err != nil {
		return
	}
	var optionErr error
	if err = raw.Control(func(fd uintptr) { optionErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_BROADCAST, 0) }); err != nil || optionErr != nil {
		return
	}
	tr.mu.Lock()
	_, ok := tr.users[id]
	if ok {
		tr.flows[socket] = id
	}
	tr.mu.Unlock()
	if !ok {
		return
	}
	defer func() { tr.mu.Lock(); delete(tr.flows, socket); tr.mu.Unlock() }()
	local := socket.LocalAddr().(*net.UDPAddr)
	reply := model.Response{BindAddr: model.AddrSpec{IP: local.IP, Port: local.Port}}
	if reply.WriteToSocks5(c) != nil {
		return
	}
	tunnel := api.NewUDPAssociateWrapper(api.NewPacketOverStreamTunnel(c))
	var mu sync.Mutex
	peers := make(map[netip.AddrPort]time.Time)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer c.Close()
		buf := make([]byte, 65535)
		for {
			n, src, err := socket.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
			mu.Lock()
			allowed := time.Now().Before(peers[src])
			mu.Unlock()
			if !allowed {
				continue
			}
			if _, err = tunnel.WriteTo(buf[:n], net.UDPAddrFromAddrPort(src)); err != nil {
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
		dst := udp.AddrPort()
		dst = netip.AddrPortFrom(dst.Addr().Unmap(), dst.Port())
		if !tr.allowedUDP(dst) {
			continue
		}
		now := time.Now()
		mu.Lock()
		if _, known := peers[dst]; !known && len(peers) >= 256 {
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
		peers[dst] = now.Add(time.Minute)
		mu.Unlock()
		if _, err = socket.WriteToUDPAddrPort(buf[:n], dst); err != nil {
			return
		}
	}
}
