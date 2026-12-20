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

	api "github.com/enfein/mieru/v3/apis/common"
	"github.com/enfein/mieru/v3/apis/model"
	"github.com/enfein/mieru/v3/pkg/appctl/appctlcommon"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"github.com/enfein/mieru/v3/pkg/common"
	"github.com/enfein/mieru/v3/pkg/protocol"
	"google.golang.org/protobuf/proto"
)

type transport struct {
	stopped atomic.Bool
	mux     *protocol.Mux
	routes  []netip.Prefix
	mu      sync.Mutex
	flows   map[net.Conn]string
	users   map[string]string
	wg      sync.WaitGroup
}

func bindings(addr netip.AddrPort) []*pb.PortBinding {
	return []*pb.PortBinding{{Port: proto.Int32(int32(addr.Port())), Protocol: pb.TransportProtocol_TCP.Enum()}}
}

func listen(addr netip.AddrPort, routes []netip.Prefix, users map[string]string) (*transport, error) {
	endpoints, e := appctlcommon.AddrPortToUnderlayProperties(addr.Addr().String(), bindings(addr), common.DefaultMTU)
	if e != nil {
		return nil, e
	}
	tr := &transport{mux: protocol.NewMux(false), routes: routes, flows: make(map[net.Conn]string)}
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
	next := make(map[string]*pb.User, len(users))
	for id, pass := range users {
		next[id] = &pb.User{Name: &id, Password: &pass}
	}
	tr.mu.Lock()
	tr.mux.SetServerUsers(next)
	tr.users = users
	var stale []net.Conn
	for c, id := range tr.flows {
		if _, ok := users[id]; !ok {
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
	dst, e := netip.ParseAddrPort(req.DstAddr.String())
	if e != nil || dst.Port() == 0 {
		return
	}
	for _, prefix := range tr.routes {
		if !prefix.Contains(dst.Addr().Unmap()) {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		out, e := new(net.Dialer).DialContext(ctx, "tcp", dst.String())
		cancel()
		if e != nil {
			return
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
		local := out.LocalAddr().(*net.TCPAddr)
		reply := model.Response{BindAddr: model.AddrSpec{IP: local.IP, Port: local.Port}}
		if reply.WriteToSocks5(c) != nil {
			return
		}
		done := make(chan struct{})
		go func() { io.Copy(out, c); out.Close(); close(done) }()
		io.Copy(c, out)
		c.Close()
		<-done
		return
	}
}
