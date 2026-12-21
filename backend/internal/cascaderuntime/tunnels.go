package cascaderuntime

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"sync"

	hyclient "github.com/apernet/hysteria/core/v2/client"
	mieruclient "github.com/enfein/mieru/v3/apis/client"
	api "github.com/enfein/mieru/v3/apis/common"
	"github.com/enfein/mieru/v3/apis/model"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
)

type exitTunnel interface {
	DialTCP(ctx context.Context, host string, port uint16) (net.Conn, error)
	DialUDP(ctx context.Context, host string, port uint16) (UDPConn, error)
	Close() error
}

func newExitTunnel(protocol string, cfg TunnelConfig) (exitTunnel, error) {
	switch protocol {
	case "hy2":
		return newHy2Tunnel(cfg)
	case "mieru":
		return newMieruTunnel(cfg)
	default:
		return nil, ErrInvalidConfig
	}
}

// --- Hysteria 2 exit tunnel client ---

type hy2Tunnel struct {
	mu     sync.Mutex
	cfg    TunnelConfig
	roots  *x509.CertPool
	client hyclient.Client
}

func newHy2Tunnel(cfg TunnelConfig) (*hy2Tunnel, error) {
	if cfg.Server == "" || cfg.Auth == "" || cfg.ServerName == "" || cfg.CAFile == "" {
		return nil, ErrInvalidConfig
	}
	pem, err := os.ReadFile(cfg.CAFile)
	if err != nil {
		return nil, fmt.Errorf("read hy2 exit CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, errors.New("invalid hy2 exit CA")
	}
	return &hy2Tunnel{cfg: cfg, roots: roots}, nil
}

func (t *hy2Tunnel) get(ctx context.Context) (hyclient.Client, error) {
	t.mu.Lock()
	if t.client != nil {
		cl := t.client
		t.mu.Unlock()
		return cl, nil
	}
	t.mu.Unlock()
	addr, err := net.ResolveUDPAddr("udp4", t.cfg.Server)
	if err != nil {
		return nil, err
	}
	type result struct {
		cl  hyclient.Client
		err error
	}
	ch := make(chan result, 1)
	go func() {
		cl, _, err := hyclient.NewClient(&hyclient.Config{
			Auth:       t.cfg.Auth,
			ServerAddr: addr,
			TLSConfig:  hyclient.TLSConfig{ServerName: t.cfg.ServerName, RootCAs: t.roots},
		})
		ch <- result{cl, err}
	}()
	select {
	case <-ctx.Done():
		go func() {
			if r := <-ch; r.cl != nil {
				_ = r.cl.Close()
			}
		}()
		return nil, ctx.Err()
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		t.mu.Lock()
		if t.client == nil {
			t.client = r.cl
			t.mu.Unlock()
			return r.cl, nil
		}
		existing := t.client
		t.mu.Unlock()
		_ = r.cl.Close()
		return existing, nil
	}
}

func (t *hy2Tunnel) invalidate(cl hyclient.Client) {
	t.mu.Lock()
	if t.client == cl {
		t.client = nil
		_ = cl.Close()
	}
	t.mu.Unlock()
}

func (t *hy2Tunnel) DialTCP(ctx context.Context, host string, port uint16) (net.Conn, error) {
	cl, err := t.get(ctx)
	if err != nil {
		return nil, err
	}
	type result struct {
		conn net.Conn
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		conn, err := cl.TCP(net.JoinHostPort(host, strconv.Itoa(int(port))))
		ch <- result{conn, err}
	}()
	select {
	case <-ctx.Done():
		t.invalidate(cl)
		go func() {
			if r := <-ch; r.conn != nil {
				_ = r.conn.Close()
			}
		}()
		return nil, ctx.Err()
	case r := <-ch:
		if r.err != nil {
			t.invalidate(cl)
			return nil, r.err
		}
		return r.conn, nil
	}
}

func (t *hy2Tunnel) DialUDP(ctx context.Context, host string, port uint16) (UDPConn, error) {
	cl, err := t.get(ctx)
	if err != nil {
		return nil, err
	}
	u, err := cl.UDP()
	if err != nil {
		t.invalidate(cl)
		return nil, err
	}
	return &hy2UDPConn{conn: u, target: net.JoinHostPort(host, strconv.Itoa(int(port)))}, nil
}

func (t *hy2Tunnel) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.client != nil {
		err := t.client.Close()
		t.client = nil
		return err
	}
	return nil
}

type hy2UDPConn struct {
	conn   hyclient.HyUDPConn
	target string
}

func (u *hy2UDPConn) WriteTo(data []byte, addr string) (int, error) {
	if addr == "" {
		addr = u.target
	}
	if err := u.conn.Send(data, addr); err != nil {
		return 0, err
	}
	return len(data), nil
}
func (u *hy2UDPConn) ReadFrom(buf []byte) (int, string, error) {
	data, addr, err := u.conn.Receive()
	if err != nil {
		return 0, "", err
	}
	if len(data) > len(buf) {
		data = data[:len(buf)]
	}
	copy(buf, data)
	return len(data), addr, nil
}
func (u *hy2UDPConn) Close() error { return u.conn.Close() }

// --- Mieru exit tunnel client ---

type mieruTunnel struct {
	mu     sync.Mutex
	cfg    TunnelConfig
	client mieruclient.Client
}

func newMieruTunnel(cfg TunnelConfig) (*mieruTunnel, error) {
	if cfg.Server == "" || cfg.User == "" || cfg.Password == "" {
		return nil, ErrInvalidConfig
	}
	if _, _, err := net.SplitHostPort(cfg.Server); err != nil {
		return nil, ErrInvalidConfig
	}
	return &mieruTunnel{cfg: cfg}, nil
}

func (t *mieruTunnel) get() (mieruclient.Client, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.client != nil {
		return t.client, nil
	}
	host, portText, err := net.SplitHostPort(t.cfg.Server)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, ErrInvalidConfig
	}
	profile := &pb.ClientProfile{
		ProfileName: protoString("cascade-exit"),
		User:        &pb.User{Name: protoString(t.cfg.User), Password: protoString(t.cfg.Password)},
		Servers: []*pb.ServerEndpoint{{
			IpAddress:    protoString(host),
			PortBindings: []*pb.PortBinding{{Port: protoInt32(int32(port)), Protocol: pb.TransportProtocol_TCP.Enum()}},
		}},
	}
	cl := mieruclient.NewClient()
	if err := cl.Store(&mieruclient.ClientConfig{Profile: profile}); err != nil {
		return nil, err
	}
	if err := cl.Start(); err != nil {
		return nil, err
	}
	t.client = cl
	return cl, nil
}

func mieruAddr(network, host string, port uint16) net.Addr {
	if ip := net.ParseIP(host); ip != nil {
		if network == "udp" {
			return &net.UDPAddr{IP: ip, Port: int(port)}
		}
		return &net.TCPAddr{IP: ip, Port: int(port)}
	}
	return &model.NetAddrSpec{Net: network, AddrSpec: model.AddrSpec{FQDN: host, Port: int(port)}}
}

func (t *mieruTunnel) DialTCP(ctx context.Context, host string, port uint16) (net.Conn, error) {
	cl, err := t.get()
	if err != nil {
		return nil, err
	}
	return cl.DialContext(ctx, mieruAddr("tcp", host, port))
}

func (t *mieruTunnel) DialUDP(ctx context.Context, host string, port uint16) (UDPConn, error) {
	cl, err := t.get()
	if err != nil {
		return nil, err
	}
	conn, err := cl.DialContext(ctx, mieruAddr("udp", host, port))
	if err != nil {
		return nil, err
	}
	pc := api.NewUDPAssociateWrapper(api.NewPacketOverStreamTunnel(conn))
	return &mieruUDPConn{pc: pc}, nil
}

func (t *mieruTunnel) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.client != nil {
		err := t.client.Stop()
		t.client = nil
		return err
	}
	return nil
}

type mieruUDPConn struct {
	pc net.PacketConn
}

func (u *mieruUDPConn) WriteTo(data []byte, addr string) (int, error) {
	udp, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return 0, err
	}
	return u.pc.WriteTo(data, udp)
}
func (u *mieruUDPConn) ReadFrom(buf []byte) (int, string, error) {
	n, addr, err := u.pc.ReadFrom(buf)
	if err != nil {
		return 0, "", err
	}
	return n, addr.String(), nil
}
func (u *mieruUDPConn) Close() error { return u.pc.Close() }

func protoString(v string) *string { return &v }
func protoInt32(v int32) *int32    { return &v }
