// avari-runtime manages Linux Direct adapters.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/awgruntime"
	"github.com/OstKost/avari-cluster/backend/internal/managed"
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
	flag.Parse()
	if os.Geteuid() != 0 || *uid <= 0 || *uid >= 1<<31 || !filepath.IsAbs(*socket) || !filepath.IsAbs(*state) || !filepath.IsAbs(*keyPath) {
		return errors.New("need root, a distinct node UID and absolute paths")
	}
	syscall.Umask(0077)
	var err error
	if cli.Interface == "" {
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
	if e != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0077 != 0 || info.Size() != 32 || !outsideState(*state, *keyPath) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return errors.New("unsafe vault key file")
	}
	key, e := os.ReadFile(*keyPath)
	if e != nil {
		return errors.New("read vault key")
	}
	defer clear(key)
	gate := &managed.Group{Adapters: make(map[string]managed.Adapter)}
	if cli.Interface != "" {
		// Abstract Linux sockets are scoped by network namespace and released
		// on process death, even if a different state path is selected.
		fence, e := net.ListenUnix("unix", &net.UnixAddr{Name: "@avari-runtime." + cli.Interface, Net: "unix"})
		if e != nil {
			return errors.New("AWG interface writer unavailable")
		}
		defer fence.Close()
		defer gate.Close()
		awg, e := awgruntime.Open(filepath.Join(*state, "runtime.db"), key, c, cli)
		if e != nil {
			return e
		}
		gate.Adapters["awg"] = awg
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
	srv := runtimeport.NewServer(gate, runtimeport.AllowUID(uint32(*uid)))
	done := make(chan error, 1)
	// On a shutdown timeout, cancel remaining requests before closing the
	// adapter group. Group.Close serializes with active adapter calls.
	defer srv.Close()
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

// Compare resolved locations so a backup of state cannot include the key
// through a nested path or an alias of the state directory.
func outsideState(state, path string) bool {
	root, err := filepath.EvalSymlinks(state)
	if err != nil {
		return false
	}
	key, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, key)
	return err == nil && !filepath.IsLocal(rel)
}
