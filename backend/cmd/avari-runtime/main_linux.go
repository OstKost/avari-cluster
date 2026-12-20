// avari-runtime manages Linux Direct adapters.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/awgruntime"
	"github.com/OstKost/avari-cluster/backend/internal/hy2runtime"
	"github.com/OstKost/avari-cluster/backend/internal/managed"
	"github.com/OstKost/avari-cluster/backend/internal/mieruruntime"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	var c awgruntime.Config
	var cli awgruntime.CLI
	flag.StringVar(&c.Owner, "owner", "", "local owner ID")
	flag.StringVar(&cli.Interface, "interface", "", "dedicated AWG interface")
	flag.StringVar(&cli.Binary, "awg", "/usr/bin/awg", "absolute path to awg")
	flag.StringVar(&cli.ServerPublic, "public-key", "", "expected server public key")
	endpoint := flag.String("endpoint", "", "server IP:port")
	route := flag.String("route", "", "additional routed IPv4 prefix for exported clients")
	pool := flag.String("pool", "", "dedicated IPv4 /24, server uses .1")
	uid := flag.Int("node-uid", -1, "unprivileged Node uid")
	state := flag.String("state", "/var/lib/avari-runtime", "private runtime directory")
	keyPath := flag.String("vault-key", "/etc/avari-runtime/key", "separate binary 32-byte key")
	socket := flag.String("socket", "/run/avari-runtime/runtime.sock", "Unix socket")
	hyListen := flag.String("hy2-listen", "", "Hy2 bind IP:port")
	hyEndpoint := flag.String("hy2-endpoint", "", "Hy2 advertised IP:port")
	hyName := flag.String("hy2-name", "", "Hy2 TLS server name")
	hyCert := flag.String("hy2-cert", "", "Hy2 certificate chain")
	hyKey := flag.String("hy2-key", "", "Hy2 TLS key")
	hyRoutes := flag.String("hy2-allow", "", "comma-separated allowed destination prefixes")
	miListen := flag.String("mieru-listen", "", "Mieru TCP bind IP:port")
	miEndpoint := flag.String("mieru-endpoint", "", "Mieru advertised IP:port")
	miRoutes := flag.String("mieru-allow", "", "comma-separated allowed destination prefixes")
	flag.Parse()
	if os.Geteuid() != 0 || *uid <= 0 || *uid >= 1<<31 || !filepath.IsAbs(*socket) || !filepath.IsAbs(*state) || !filepath.IsAbs(*keyPath) {
		return errors.New("need root, a distinct node UID and absolute paths")
	}
	syscall.Umask(0077)
	var err error
	if cli.Interface == "" && *hyListen == "" && *miListen == "" {
		return errors.New("no runtime protocol configured")
	}
	if cli.Interface != "" {
		if c.Endpoint, err = netip.ParseAddrPort(*endpoint); err != nil {
			return errors.New("invalid endpoint")
		}
		if c.Pool, err = netip.ParsePrefix(*pool); err != nil {
			return errors.New("invalid pool")
		}
		if *route != "" {
			if c.Route, err = netip.ParsePrefix(*route); err != nil {
				return errors.New("invalid client route")
			}
		}
		c.ServerPublic = cli.ServerPublic
	}
	for _, dir := range []string{*state, filepath.Dir(*socket)} {
		info, e := os.Lstat(dir)
		if e != nil || !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 || dir == *state && info.Mode().Perm()&0077 != 0 {
			return errors.New("unsafe runtime directory")
		}
	}
	info, e := os.Lstat(*keyPath)
	if e != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0077 != 0 || info.Size() != 32 || filepath.Dir(*keyPath) == *state {
		return errors.New("unsafe vault key file")
	}
	key, e := os.ReadFile(*keyPath)
	if e != nil {
		return errors.New("read vault key")
	}
	defer clear(key)
	gate := &managed.Group{Adapters: make(map[string]managed.Adapter)}
	defer gate.Close()
	if cli.Interface != "" {
		// Abstract Linux sockets are scoped by network namespace and released
		// on process death, even if a different state path is selected.
		fence, e := net.ListenUnix("unix", &net.UnixAddr{Name: "@avari-runtime." + cli.Interface, Net: "unix"})
		if e != nil {
			return errors.New("AWG interface writer unavailable")
		}
		defer fence.Close()
		awg, e := awgruntime.Open(filepath.Join(*state, "runtime.db"), key, c, cli)
		if e != nil {
			return e
		}
		gate.Adapters["awg"] = awg
	}
	if *miListen != "" {
		mc := mieruruntime.Config{Owner: c.Owner}
		if mc.Listen, e = netip.ParseAddrPort(*miListen); e != nil {
			return errors.New("invalid Mieru listen address")
		}
		if mc.Endpoint, e = netip.ParseAddrPort(*miEndpoint); e != nil {
			return errors.New("invalid Mieru endpoint")
		}
		for _, raw := range strings.Split(*miRoutes, ",") {
			r, e := netip.ParsePrefix(raw)
			if e != nil {
				return errors.New("invalid Mieru destination prefix")
			}
			mc.Routes = append(mc.Routes, r)
		}
		mi, e := mieruruntime.Open(filepath.Join(*state, "mieru.db"), key, mc)
		if e != nil {
			return e
		}
		gate.Adapters["mieru"] = mi
	}
	if *hyListen != "" {
		hc := hy2runtime.Config{Owner: c.Owner, ServerName: *hyName}
		if hc.Listen, e = netip.ParseAddrPort(*hyListen); e != nil || hc.Listen.Port() == 0 {
			return errors.New("invalid Hy2 listen address")
		}
		if hc.Endpoint, e = netip.ParseAddrPort(*hyEndpoint); e != nil {
			return errors.New("invalid Hy2 endpoint")
		}
		info, err := os.Lstat(*hyKey)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
			return errors.New("unsafe Hy2 key file")
		}
		if hc.Certificate, e = tls.LoadX509KeyPair(*hyCert, *hyKey); e != nil {
			return errors.New("cannot load Hy2 identity")
		}
		for _, raw := range strings.Split(*hyRoutes, ",") {
			r, e := netip.ParsePrefix(raw)
			if e != nil {
				return errors.New("invalid Hy2 destination prefix")
			}
			hc.Routes = append(hc.Routes, r)
		}
		hy, e := hy2runtime.Open(filepath.Join(*state, "hy2.db"), key, hc)
		if e != nil {
			return e
		}
		gate.Adapters["hy2"] = hy
	}
	clear(key)
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	if err = gate.Recover(ctx); err != nil {
		return err
	}
	if info, e := os.Lstat(*socket); e == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return errors.New("unexpected socket path")
		}
		if err = os.Remove(*socket); err != nil {
			return err
		}
	}
	l, e := net.ListenUnix("unix", &net.UnixAddr{Name: *socket, Net: "unix"})
	if e != nil {
		return e
	}
	defer l.Close()
	if e = os.Chown(*socket, *uid, -1); e != nil {
		return e
	}
	if e = os.Chmod(*socket, 0600); e != nil {
		return e
	}
	srv := runtimeport.NewServer(gate, func(conn *net.UnixConn) bool {
		raw, e := conn.SyscallConn()
		if e != nil {
			return false
		}
		ok := false
		err := raw.Control(func(fd uintptr) {
			peer, e := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
			ok = e == nil && int(peer.Uid) == *uid
		})
		return err == nil && ok
	})
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			stop, end := context.WithTimeout(context.Background(), 10*time.Second)
			defer end()
			return srv.Shutdown(stop)
		case <-ticker.C:
			if gate.Recover(ctx) != nil {
				log.Print("runtime reconciliation unavailable")
			}
		case err := <-done:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		}
	}
}
