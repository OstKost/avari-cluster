// Package mieruruntime serves authenticated Mieru connections.
package mieruruntime

import (
	"context"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
	"github.com/OstKost/avari-cluster/backend/internal/cascaderuntime"
	api "github.com/enfein/mieru/v3/apis/common"
	"github.com/enfein/mieru/v3/apis/model"
	"github.com/enfein/mieru/v3/pkg/appctl/appctlcommon"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"github.com/enfein/mieru/v3/pkg/common"
	"github.com/enfein/mieru/v3/pkg/protocol"
	"google.golang.org/protobuf/proto"
)

type transport struct {
	stopped     atomic.Bool
	mux         *protocol.Mux
	routes      []netip.Prefix
	mu          sync.Mutex
	flows       map[net.Conn]string
	users       map[string]string
	serviceAuth map[string]string
	router      cascaderuntime.Router
	wg          sync.WaitGroup
}

func bindings(addr netip.AddrPort) []*pb.PortBinding {
	return []*pb.PortBinding{{Port: proto.Int32(int32(addr.Port())), Protocol: pb.TransportProtocol_TCP.Enum()}}
}

func listen(addr netip.AddrPort, routes []netip.Prefix, users map[string]string, router cascaderuntime.Router) (*transport, error) {
	endpoints, e := appctlcommon.AddrPortToUnderlayProperties(addr.Addr().String(), bindings(addr), common.DefaultMTU)
	if e != nil {
		return nil, e
	}
	tr := &transport{mux: protocol.NewMux(false), routes: routes, flows: make(map[net.Conn]string), router: router}
	tr.mux.SetEndpoints(endpoints)
	tr.replace(users)
	if e = tr.mux.Start(); e != nil {
		tr.mux.Close()
		return nil, e
	}
	tr.wg.Add(1)
	go func() {
		defer tr.wg.Done()
		defer tr.stopped.Store(true)
		for {
			c, e := tr.mux.Accept()
			if e != nil {
				return
			}
			tr.wg.Add(1)
			go func() { defer tr.wg.Done(); tr.serve(c) }()
		}
	}()
	return tr, nil
}

// Names are unique to one credential generation. Never recycle a name
// with another password, since existing underlays retain their identity.
func (tr *transport) replace(users map[string]string) {
	merged := make(map[string]string, len(users)+len(tr.serviceAuth))
	for id, pass := range users {
		merged[id] = pass
	}
	for id, pass := range tr.serviceAuth {
		merged[id] = pass
	}
	next := make(map[string]*pb.User, len(merged))
	for id, pass := range merged {
		next[id] = &pb.User{Name: &id, Password: &pass}
	}
	tr.mu.Lock()
	tr.mux.SetServerUsers(next)
	tr.users = merged
	var stale []net.Conn
	for c, id := range tr.flows {
		if _, ok := merged[id]; !ok {
			stale = append(stale, c)
		}
	}
	tr.mu.Unlock()
	for _, c := range stale {
		c.Close()
	}
}
func (tr *transport) close() {
	tr.replace(nil)
	tr.mux.Close()
	tr.wg.Wait()
}
func (tr *transport) serve(c net.Conn) {
	defer c.Close()
	u, ok := c.(api.UserContext)
	if !ok {
		return
	}
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var req model.Request
	if req.ReadFromSocks5(c) != nil || (req.Command != 1 && req.Command != 3) {
		return
	}
	c.SetReadDeadline(time.Time{})
	id := u.UserName()
	tr.mu.Lock()
	_, ok = tr.users[id]
	if ok {
		tr.flows[c] = id
	}
	tr.mu.Unlock()
	if !ok {
		return
	}
	defer func() { tr.mu.Lock(); delete(tr.flows, c); tr.mu.Unlock() }()
	if req.Command == 3 {
		tr.serveUDP(c, id)
		return
	}
	host := req.DstAddr.FQDN
	if host == "" && len(req.DstAddr.IP) > 0 {
		host = req.DstAddr.IP.String()
	}
	if host == "" || req.DstAddr.Port < 1 || req.DstAddr.Port > 65535 {
		return
	}
	var out net.Conn
	var e error
	if tr.router != nil && tr.router.Route(host, uint16(req.DstAddr.Port), "tcp") == cascade.Cascade {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		out, e = tr.router.DialExitTCP(ctx, host, uint16(req.DstAddr.Port))
		cancel()
		if e != nil {
			return
		}
	} else {
		dst, err := resolveDst(req.DstAddr)
		if err != nil && tr.router != nil {
			resolved, rerr := tr.router.ResolveHost(context.Background(), host)
			if rerr != nil {
				return
			}
			ip := net.ParseIP(resolved)
			if ip == nil {
				return
			}
			dst = netip.AddrPortFrom(netip.MustParseAddr(resolved), uint16(req.DstAddr.Port))
			err = nil
		}
		if err != nil {
			return
		}
		allowed := false
		for _, prefix := range tr.routes {
			if prefix.Contains(dst.Addr().Unmap()) {
				allowed = true
				break
			}
		}
		if !allowed {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, e = new(net.Dialer).DialContext(ctx, "tcp", dst.String())
		cancel()
		if e != nil {
			return
		}
	}
	defer out.Close()
	tr.mu.Lock()
	_, ok = tr.users[id]
	if ok {
		tr.flows[out] = id
	}
	tr.mu.Unlock()
	if !ok {
		return
	}
	defer func() { tr.mu.Lock(); delete(tr.flows, out); tr.mu.Unlock() }()
	bind := model.AddrSpec{IP: net.IPv4(127, 0, 0, 1), Port: 0}
	if local, ok := out.LocalAddr().(*net.TCPAddr); ok {
		bind = model.AddrSpec{IP: local.IP, Port: local.Port}
	}
	reply := model.Response{BindAddr: bind}
	if reply.WriteToSocks5(c) != nil {
		return
	}
	done := make(chan struct{})
	go func() { io.Copy(out, c); out.Close(); close(done) }()
	io.Copy(c, out)
	c.Close()
	<-done
}

func resolveDst(spec model.AddrSpec) (netip.AddrPort, error) {
	if len(spec.IP) > 0 {
		ip, ok := netip.AddrFromSlice(spec.IP)
		if !ok || !ip.IsValid() || spec.Port < 1 || spec.Port > 65535 {
			return netip.AddrPort{}, io.EOF
		}
		return netip.AddrPortFrom(ip.Unmap(), uint16(spec.Port)), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", spec.FQDN)
	if err != nil || len(ips) == 0 {
		return netip.AddrPort{}, err
	}
	return netip.AddrPortFrom(ips[0].Unmap(), uint16(spec.Port)), nil
}
