// avari-runtime manages Linux Direct adapters.
package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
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
	"github.com/OstKost/avari-cluster/backend/internal/cascade"
	"github.com/OstKost/avari-cluster/backend/internal/cascaderuntime"
	"github.com/OstKost/avari-cluster/backend/internal/hy2runtime"
	"github.com/OstKost/avari-cluster/backend/internal/managed"
	"github.com/OstKost/avari-cluster/backend/internal/mieruruntime"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
	"github.com/OstKost/avari-cluster/backend/internal/vlessruntime"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// checkVlessAvailability blocks VLESS + REALITY configuration while the
// protocol is temporarily disabled everywhere (owner decision 2026-12-23).
func checkVlessAvailability(listen, endpoint, target, sni, shortID, key, routes string) error {
	if listen != "" || endpoint != "" || target != "" || sni != "" || shortID != "" || key != "" || routes != "" {
		return errors.New("VLESS + REALITY is disabled")
	}
	return nil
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
	fullTunnel := flag.Bool("full-tunnel", false, "export full-tunnel client AllowedIPs with DNS")
	awgDNS := flag.String("dns", "", "comma-separated DNS resolvers exported for full-tunnel AWG clients")
	uid := flag.Int("node-uid", -1, "unprivileged Node uid")
	observer := flag.Int("observer-uid", -1, "optional distinct local read-only operator UID")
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
	vlListen := flag.String("vless-listen", "", "VLESS TCP bind IP:port")
	vlEndpoint := flag.String("vless-endpoint", "", "VLESS advertised IP:port")
	vlTarget := flag.String("vless-target", "", "REALITY TLS target IP:port")
	vlSNI := flag.String("vless-sni", "", "REALITY server name")
	vlShort := flag.String("vless-short-id", "", "REALITY short ID (16 lowercase hex digits)")
	vlKey := flag.String("vless-key", "", "separate binary X25519 private key file")
	vlRoutes := flag.String("vless-allow", "", "comma-separated allowed destination prefixes")
	var cascadeConfigs stringList
	flag.Var(&cascadeConfigs, "cascade-config", "optional absolute path to cascade runtime JSON config (repeatable)")
	hyServiceFile := flag.String("hy2-service-token-file", "", "optional 0600 file with Hy2 exit service token")
	miServiceFile := flag.String("mieru-service-auth-file", "", "optional 0600 JSON file {user:password} for Mieru exit service")
	flag.Parse()
	if err := checkVlessAvailability(*vlListen, *vlEndpoint, *vlTarget, *vlSNI, *vlShort, *vlKey, *vlRoutes); err != nil {
		return err
	}
	if os.Geteuid() != 0 || *uid <= 0 || *uid >= 1<<31 || !filepath.IsAbs(*socket) || !filepath.IsAbs(*state) || !filepath.IsAbs(*keyPath) {
		return errors.New("need root, a distinct node UID and absolute paths")
	}
	if *observer != -1 && (*observer <= 0 || *observer >= 1<<31 || *observer == *uid) {
		return errors.New("need distinct unprivileged observer UID")
	}
	syscall.Umask(0077)
	var err error
	if *hyListen == "" && (*hyName != "" || *hyCert != "" || *hyKey != "" || *hyEndpoint != "" || *hyRoutes != "") {
		return errors.New("missing Hy2 listen address")
	}
	if *miListen == "" && (*miEndpoint != "" || *miRoutes != "") {
		return errors.New("missing Mieru listen address")
	}
	if cli.Interface == "" && *hyListen == "" && *miListen == "" && *vlListen == "" {
		return errors.New("no runtime protocol configured")
	}
	for _, path := range append(append([]string{}, cascadeConfigs...), *hyServiceFile, *miServiceFile) {
		if path != "" && (!filepath.IsAbs(path) || filepath.Clean(path) != path) {
			return errors.New("config path must be absolute")
		}
	}
	if cli.Interface != "" {
		c.FullTunnel = *fullTunnel
		c.DNS = strings.TrimSpace(*awgDNS)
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
	if !trustedDirectory(*state, true) || !trustedDirectory(filepath.Dir(*socket), false) {
		return errors.New("unsafe runtime directory")
	}
	key, e := readIdentity(*keyPath, true)
	defer clear(key)
	if e != nil || len(key) != 32 || !outsideState(*state, *keyPath) {
		return errors.New("unsafe vault key file")
	}
	stateLock, e := lockState(*state)
	if e != nil {
		return errors.New("runtime state writer unavailable")
	}
	defer stateLock.Close()
	socketLock, e := lockSocket(*socket)
	if e != nil {
		return errors.New("runtime socket writer unavailable")
	}
	defer socketLock.Close()
	readPath := *socket + ".read"
	if *observer != -1 {
		readLock, e := lockSocket(readPath)
		if e != nil {
			return errors.New("runtime observer socket unavailable")
		}
		defer readLock.Close()
	}
	var cascadeGates []*cascaderuntime.Gate
	var cascadeFiles []cascaderuntime.FileConfig
	for _, path := range cascadeConfigs {
		// The cascade config may contain local exit tunnel credentials.
		raw, err := readIdentity(path, true)
		if err != nil || !outsideState(*state, path) {
			for _, opened := range cascadeGates {
				_ = opened.Close()
			}
			return errors.New("unsafe cascade config file")
		}
		cascadeFile, err := cascaderuntime.ParseConfig(raw)
		if err != nil {
			for _, opened := range cascadeGates {
				_ = opened.Close()
			}
			return errors.New("invalid cascade config")
		}
		for _, prev := range cascadeFiles {
			if prev.CascadeID == cascadeFile.CascadeID || prev.Protocol == cascadeFile.Protocol {
				for _, opened := range cascadeGates {
					_ = opened.Close()
				}
				return errors.New("duplicate cascade config")
			}
		}
		cascadeGate, err := cascaderuntime.Open(filepath.Join(*state, "cascade.db"), cascadeFile)
		if err != nil {
			for _, opened := range cascadeGates {
				_ = opened.Close()
			}
			return err
		}
		cascadeGates = append(cascadeGates, cascadeGate)
		cascadeFiles = append(cascadeFiles, cascadeFile)
	}
	gate := &managed.Group{Adapters: make(map[string]managed.Adapter)}
	var managedGate *runtimeGate
	defer func() {
		if managedGate != nil {
			_ = managedGate.Close()
		} else {
			for _, cascadeGate := range cascadeGates {
				_ = cascadeGate.Close()
			}
			_ = gate.Close()
		}
	}()
	if cli.Interface != "" {
		// Abstract Linux sockets are scoped by network namespace and released
		// on process death, even if a different state path is selected.
		fence, e := net.ListenUnix("unix", &net.UnixAddr{Name: "@avari-runtime." + cli.Interface, Net: "unix"})
		if e != nil {
			return errors.New("AWG interface writer unavailable")
		}
		defer fence.Close()
		awg, e := awgruntime.Open(filepath.Join(*state, databases["awg"]), key, c, cli)
		if e != nil {
			return e
		}
		gate.Adapters["awg"] = awg
	}
	if *vlListen != "" {
		// Unreachable while checkVlessAvailability blocks VLESS flags; kept for
		// an explicit future re-enable of the existing adapter.
		vc := vlessruntime.Config{Owner: c.Owner, Reality: vlessruntime.Reality{SNI: *vlSNI, ShortID: *vlShort}}
		if vc.Listen, e = netip.ParseAddrPort(*vlListen); e != nil {
			return errors.New("invalid VLESS listen address")
		}
		if vc.Reality.Endpoint, e = netip.ParseAddrPort(*vlEndpoint); e != nil {
			return errors.New("invalid VLESS endpoint")
		}
		if vc.Target, e = netip.ParseAddrPort(*vlTarget); e != nil {
			return errors.New("invalid REALITY target")
		}
		for _, raw := range strings.Split(*vlRoutes, ",") {
			r, e := netip.ParsePrefix(raw)
			if e != nil {
				return errors.New("invalid VLESS destination prefix")
			}
			vc.Routes = append(vc.Routes, r)
		}
		private, err := readIdentity(*vlKey, true)
		defer clear(private)
		if err != nil || !outsideState(*state, *vlKey) || bytes.Equal(private, key) || len(private) != 32 || bytes.Equal(private, make([]byte, 32)) {
			return errors.New("unsafe REALITY identity")
		}
		vc.PrivateKey, e = ecdh.X25519().NewPrivateKey(private)
		clear(private)
		if e != nil {
			return errors.New("invalid REALITY identity")
		}
		vc.Reality.PublicKey = base64.RawURLEncoding.EncodeToString(vc.PrivateKey.PublicKey().Bytes())
		vl, e := vlessruntime.Open(filepath.Join(*state, databases["vless"]), key, vc)
		if e != nil {
			return e
		}
		gate.Adapters["vless"] = vl
	}
	if *miListen != "" {
		mc := mieruruntime.Config{Owner: c.Owner}
		for i, cascadeFile := range cascadeFiles {
			if cascadeFile.Protocol == "mieru" {
				mc.Router = cascadeGates[i]
			}
		}
		if *miServiceFile != "" {
			raw, err := readIdentity(*miServiceFile, true)
			if err != nil || !outsideState(*state, *miServiceFile) {
				return errors.New("unsafe Mieru service auth file")
			}
			var auth map[string]string
			if json.Unmarshal(raw, &auth) != nil || len(auth) == 0 {
				return errors.New("invalid Mieru service auth file")
			}
			for user, pass := range auth {
				if user == "" || pass == "" {
					return errors.New("invalid Mieru service auth entry")
				}
			}
			mc.ServiceAuth = auth
		}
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
		mi, e := mieruruntime.Open(filepath.Join(*state, databases["mieru"]), key, mc)
		if e != nil {
			return e
		}
		gate.Adapters["mieru"] = mi
	}
	if *hyListen != "" {
		hc := hy2runtime.Config{Owner: c.Owner, ServerName: *hyName}
		for i, cascadeFile := range cascadeFiles {
			if cascadeFile.Protocol == "hy2" {
				hc.Router = cascadeGates[i]
			}
		}
		if *hyServiceFile != "" {
			raw, err := readIdentity(*hyServiceFile, true)
			if err != nil || !outsideState(*state, *hyServiceFile) {
				return errors.New("unsafe Hy2 service token file")
			}
			hc.ServiceToken = strings.TrimSpace(string(raw))
			if hc.ServiceToken == "" {
				return errors.New("empty Hy2 service token")
			}
		}
		if hc.Listen, e = netip.ParseAddrPort(*hyListen); e != nil || hc.Listen.Port() == 0 {
			return errors.New("invalid Hy2 listen address")
		}
		if hc.Endpoint, e = netip.ParseAddrPort(*hyEndpoint); e != nil || hc.Endpoint.Port() == 0 {
			return errors.New("invalid Hy2 endpoint")
		}
		cert, err := readIdentity(*hyCert, false)
		if err != nil {
			return errors.New("unsafe Hy2 certificate file")
		}
		private, err := readIdentity(*hyKey, true)
		defer clear(private)
		if err != nil || !outsideState(*state, *hyKey) {
			return errors.New("unsafe Hy2 key file")
		}
		hc.Certificate, e = tls.X509KeyPair(cert, private)
		clear(private)
		if e != nil {
			return errors.New("cannot load Hy2 identity")
		}
		for _, raw := range strings.Split(*hyRoutes, ",") {
			r, e := netip.ParsePrefix(raw)
			if e != nil {
				return errors.New("invalid Hy2 destination prefix")
			}
			hc.Routes = append(hc.Routes, r)
		}
		hy, e := hy2runtime.Open(filepath.Join(*state, databases["hy2"]), key, hc)
		if e != nil {
			return e
		}
		gate.Adapters["hy2"] = hy
	}
	clear(key)
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	managedGate = newRuntimeGate(trackStores(gate, *state), cascadeGates, cascadeFiles)
	if err = managedGate.Recover(ctx); err != nil {
		return err
	}
	for _, cascadeGate := range cascadeGates {
		if err = cascadeGate.Start(ctx); err != nil {
			return err
		}
	}
	done := make(chan error, 2)
	if *observer != -1 {
		reader, e := listenFor(readPath, *observer)
		if e != nil {
			return e
		}
		defer reader.Close()
		status := runtimeport.NewObserverServer(gate, runtimeport.AllowUID(uint32(*observer)))
		defer status.Close()
		go func() { done <- status.Serve(reader) }()
	}
	l, e := listenFor(*socket, *uid)
	if e != nil {
		return e
	}
	defer l.Close()
	srv := runtimeport.NewServer(managedGate, runtimeport.AllowUID(uint32(*uid)))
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
			if managedGate.Recover(ctx) != nil {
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

func listenFor(path string, uid int) (*net.UnixListener, error) {
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err = os.Chmod(path, 0600); err == nil {
		err = os.Chown(path, uid, -1)
	}
	if err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// runtimeGate composes profile adapters with the optional cascade datapaths.
type runtimeGate struct {
	*inventoryGate
	cascades map[string]*cascaderuntime.Gate
	order    []*cascaderuntime.Gate
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func newRuntimeGate(inventory *inventoryGate, gates []*cascaderuntime.Gate, files []cascaderuntime.FileConfig) *runtimeGate {
	g := &runtimeGate{inventoryGate: inventory, cascades: make(map[string]*cascaderuntime.Gate, len(gates))}
	for i, gate := range gates {
		g.cascades[files[i].CascadeID] = gate
		g.order = append(g.order, gate)
	}
	return g
}

func (g *runtimeGate) CascadeAvailable() bool { return g != nil && len(g.cascades) > 0 }

func (g *runtimeGate) ApplyCascade(ctx context.Context, operationID string, cfg cascade.Config) error {
	if g == nil {
		return cascade.ErrInvalid
	}
	gate := g.cascades[cfg.CascadeID]
	if gate == nil {
		return cascade.ErrInvalid
	}
	return gate.ApplyCascade(ctx, operationID, cfg)
}

func (g *runtimeGate) ObserveCascade(ctx context.Context, cascadeID string) (*cascade.Observation, error) {
	if g == nil {
		return nil, cascade.ErrInvalid
	}
	gate := g.cascades[cascadeID]
	if gate == nil {
		return nil, cascade.ErrInvalid
	}
	return gate.ObserveCascade(ctx, cascadeID)
}

func (g *runtimeGate) Recover(ctx context.Context) error {
	if err := g.inventoryGate.Group.Recover(ctx); err != nil {
		return err
	}
	var err error
	for _, gate := range g.order {
		err = errors.Join(err, gate.Recover(ctx))
	}
	return err
}

func (g *runtimeGate) Close() error {
	var err error
	for _, gate := range g.order {
		err = errors.Join(err, gate.Close())
	}
	return errors.Join(err, g.inventoryGate.Group.Close())
}
