// avari-node composes the experimental node contracts for an isolated local cluster.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/passkey"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/tma"
	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/coordination"
	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/ownerresult"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	mcptransport "github.com/OstKost/avari-cluster/backend/internal/node/transport/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/trustgrpc"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
)

type config struct {
	TrustMaxAge                                                       string
	Cluster, Node, DataDir, HTTPS, GRPC, Socket                       string
	Certificate, TLSKey, PeerCA, OperatorCA, OperatorCert, SigningKey string
	Root                                                              []byte
	Membership, Grants                                                []string
	Peers                                                             []struct{ ID, Address, ServerName string }
	Auth                                                              *authConfig
	Discovery                                                         *discoveryConfig
	Monitoring                                                        *monitoringConfig
	MCP                                                               *mcpConfig
}

type mcpConfig struct {
	Enabled      bool `json:"enabled"`
	TokenTTLDays int  `json:"token_ttl_days,omitempty"`
}

type monitoringConfig struct {
	CollectorURL   string
	CollectorToken string
}

type discoveryConfig struct {
	Payload   []byte
	Signature []byte
}

type authConfig struct {
	Accounts       []accountConfig
	TrustedOrigins []string
	TMA            *tmaConfig
	Passkey        *passkeyConfig
	// Registration is accepted for compatibility with v6 configs but ignored:
	// role-based sessions do not use an authority key for registration.
	Registration json.RawMessage
}

type accountConfig struct {
	ActorID, Login, PasswordHash, Role string
	TelegramUserID                     int64
}

type tmaConfig struct {
	BotID                          int64
	PublicKey, MaxAge              string
	FallbackURL, FallbackPublicKey string
}

type passkeyConfig struct {
	RPID    string
	Origins []string
}

func main() {
	path := flag.String("config", "", "path to local cluster JSON configuration")
	verify := flag.Bool("verify-runtime", false, "compare stopped Owner state to live runtime without applying changes")
	flag.Parse()
	if err := start(*path, *verify); err != nil {
		log.Fatal(err)
	}
}

func start(path string, verify bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var c config
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("expected one configuration object")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if verify {
		return verifyRuntime(ctx, c)
	}
	return run(ctx, c)
}

func local(addr string) bool {
	a, e := netip.ParseAddrPort(addr)
	return e == nil && a.Addr().IsLoopback() && a.Addr().Zone() == "" && a.Port() != 0
}

func readPEM(path, typ string) ([]byte, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	block, rest := pem.Decode(b)
	if block == nil || block.Type != typ || len(rest) != 0 {
		return nil, fmt.Errorf("expected a single %s", typ)
	}
	return block.Bytes, nil
}

type operator struct{ cert *x509.Certificate }

func (o operator) AuthorizeOperation(_ context.Context, r *http.Request, _ string) error {
	if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 || !o.cert.Equal(r.TLS.PeerCertificates[0]) || !time.Now().Before(o.cert.NotAfter) {
		return trust.ErrUnauthorized
	}
	return nil
}

// The open descriptor holds the exclusive lock until both servers and the
// coordinator have stopped. The persisted ID also prevents reusing another
// member's pending operations after a configuration change.
func lockNode(dir, id string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, "node.id"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (*os.File, error) { f.Close(); return nil, e }
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fail(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "quarantine")); !os.IsNotExist(err) {
		return fail(errors.New("restored node is quarantined"))
	}
	previous, err := io.ReadAll(io.LimitReader(f, 129))
	if err != nil {
		return fail(err)
	}
	if len(previous) == 0 {
		if _, err := f.WriteString(id); err != nil {
			return fail(err)
		}
		if err := f.Sync(); err != nil {
			return fail(err)
		}
	} else if string(previous) != id {
		return fail(errors.New("data directory belongs to another node"))
	}
	return f, nil
}

func run(ctx context.Context, c config) error {
	if !local(c.HTTPS) || !local(c.GRPC) || !filepath.IsAbs(c.Socket) || !filepath.IsAbs(c.DataDir) || c.Cluster == "" || c.Node == "" || len(c.Node) > 128 || len(c.Root) != ed25519.PublicKeySize {
		return errors.New("invalid local node configuration")
	}
	mcpTTL, err := mcpTokenTTL(c)
	if err != nil {
		return err
	}
	for _, p := range c.Peers {
		if !local(p.Address) {
			return errors.New("expected loopback peer")
		}
	}
	pair, err := tls.LoadX509KeyPair(c.Certificate, c.TLSKey)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	ca, err := os.ReadFile(c.PeerCA)
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return errors.New("invalid peer CA")
	}
	intermediate := x509.NewCertPool()
	for _, der := range pair.Certificate[1:] {
		cert, e := x509.ParseCertificate(der)
		if e != nil {
			return e
		}
		intermediate.AddCert(cert)
	}
	for _, usage := range []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth} {
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediate, KeyUsages: []x509.ExtKeyUsage{usage}}); err != nil {
			return err
		}
	}
	der, err := readPEM(c.OperatorCert, "CERTIFICATE")
	if err != nil {
		return err
	}
	op, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	if op.IsCA || string(op.RawSubjectPublicKeyInfo) == string(leaf.RawSubjectPublicKeyInfo) {
		return errors.New("expected independent operator leaf")
	}
	operators := x509.NewCertPool()
	operatorCA, err := os.ReadFile(c.OperatorCA)
	if err != nil {
		return err
	}
	if !operators.AppendCertsFromPEM(operatorCA) {
		return errors.New("invalid operator CA")
	}
	if _, err := op.Verify(x509.VerifyOptions{Roots: operators, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		return err
	}
	keyDER, err := readPEM(c.SigningKey, "PRIVATE KEY")
	if err != nil {
		return err
	}
	k, err := x509.ParsePKCS8PrivateKey(keyDER)
	if err != nil {
		return err
	}
	key, ok := k.(ed25519.PrivateKey)
	if !ok {
		return errors.New("expected Ed25519 result key")
	}
	if err := os.MkdirAll(c.DataDir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(c.DataDir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("expected private node data directory")
	}
	lock, err := lockNode(c.DataDir, c.Node)
	if err != nil {
		return err
	}
	defer lock.Close()
	reg, err := trust.OpenRegistry(filepath.Join(c.DataDir, "trust.db"), c.Cluster, c.Root)
	if err != nil {
		return err
	}
	defer reg.Close()
	for _, t := range c.Membership {
		if err := reg.ApplyMembership(ctx, t); err != nil {
			return err
		}
	}
	id, err := reg.PeerID(ctx, leaf)
	if err != nil || id != c.Node {
		return errors.New("local TLS identity not enrolled")
	}
	pub, err := reg.ResolveOwner(ctx, id)
	if err != nil || !pub.Equal(key.Public()) {
		return errors.New("unregistered result signing key")
	}
	for _, t := range c.Grants {
		if err := reg.ApplyGrantEvent(ctx, t); err != nil {
			return err
		}
	}
	users, err := catalog.Open(ctx, reg, id)
	if err != nil {
		return err
	}
	store, err := storage.Open(filepath.Join(c.DataDir, "operations.db"))
	if err != nil {
		return err
	}
	defer store.Close()
	var age time.Duration
	if c.TrustMaxAge != "" {
		age, err = time.ParseDuration(c.TrustMaxAge)
		if err != nil {
			return err
		}
	}
	freshness, err := trust.NewFreshness(reg, id, age, time.Now)
	if err != nil {
		return err
	}
	rootPub := ed25519.PublicKey(c.Root)
	gate := runtimeport.NewClient(c.Socket)
	adminStore, err := admin.Open(filepath.Join(c.DataDir, "admin.db"), c.Cluster, id, rootPub, time.Now, reg)
	if err != nil {
		return err
	}
	defer adminStore.Close()
	adminStore.SetFreshness(freshness)
	adminStore.SetCascadeGate(gate)
	verifier, err := trust.New(c.Cluster, c.Root, freshness, time.Now)
	if err != nil {
		return err
	}
	service, err := commands.New(id, store, verifier)
	if err != nil {
		return err
	}
	publisher, err := ownerresult.NewPublisher(c.Cluster, id, key, store)
	if err != nil {
		return err
	}
	results, err := ownerresult.NewReceiver(c.Cluster, reg, store)
	if err != nil {
		return err
	}
	serverTLS := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots}
	rpc, err := trustgrpc.NewServer(serverTLS, reg, store, publisher, reg)
	if err != nil {
		return err
	}
	trustgrpc.RegisterCatalogReplication(rpc, reg, users, key)
	var catalogPeers []catalog.IntentSource
	catalogReceiptPeers := map[string]catalog.ReceiptSource{}
	catalogPagePeers := map[string]catalog.PageSource{}
	var peers []coordination.Peer
	for _, p := range c.Peers {
		client, err := trustgrpc.NewClient(p.Address, &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair}, ServerName: p.ServerName, RootCAs: roots}, p.ID, reg)
		if err != nil {
			return err
		}
		defer client.Close()
		catalogPeers = append(catalogPeers, client)
		catalogReceiptPeers[p.ID] = client
		catalogPagePeers[p.ID] = client
		peers = append(peers, coordination.Peer{ID: p.ID, Client: client})
	}
	worker := &runtime.Worker{Store: store, Reconciler: &runtime.Reconciler{Store: store, Gate: gate, Guard: service}}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	events := liveRegistry{reg, leaf, id, cancel}
	coord, err := coordination.New(id, store, service, events, results, worker, peers, 16, 2*time.Second)
	if err != nil {
		return err
	}
	auth := operator{op}
	authSvc, err := buildAuthService(c, authDBPath(c.DataDir), id)
	if err != nil {
		return err
	}
	defer authSvc.Accounts.Close()
	authSvc.Store = store
	authSvc.Catalog = users
	authSvc.Registry = reg
	authSvc.Freshness = freshness
	authSvc.Submitter = service
	authSvc.NodeID = id
	authSvc.ClusterID = c.Cluster
	authSvc.Admin = adminStore
	authSvc.Profiles = store
	authSvc.MCPTokenTTL = mcpTTL
	authSvc.AuthorizeAction = func(ctx context.Context, role, action string) error {
		if !trust.RoleAllows(role, action) {
			return trust.ErrUnauthorized
		}
		if trust.IsCriticalGrantAction(action) {
			return freshness.RequireFresh(ctx)
		}
		return nil
	}
	readAuth := readAuthorizer{operator: auth, sessions: authSvc}
	api, err := httpapi.New(service, combinedOperationReader{primary: store, admin: adminStore}, readAuth)
	if err != nil {
		return err
	}
	var failures atomic.Uint64
	mux := http.NewServeMux()
	directory := httpapi.NewDirectory(c.Cluster, rootPub, store)
	if c.Discovery != nil {
		var d httpapi.Directory
		if err := json.Unmarshal(c.Discovery.Payload, &d); err != nil {
			return err
		}
		if err := directory.Publish(d, c.Discovery.Signature); err != nil {
			return err
		}
	}
	directory.Register(mux, id)
	if err := httpapi.RegisterAuth(mux, authSvc); err != nil {
		return err
	}
	if err := httpapi.RegisterSessionCommands(mux, service, authSvc); err != nil {
		return err
	}
	clientAPI := &httpapi.ClientAPI{Auth: authSvc, Store: store, Catalog: users, Registry: reg, Freshness: freshness, NodeID: id, ClusterID: c.Cluster, Admin: adminStore, OperatorAllowed: func(r *http.Request) bool { return auth.AuthorizeOperation(r.Context(), r, "") == nil }}
	if c.Monitoring != nil {
		clientAPI.CollectorURL = c.Monitoring.CollectorURL
		clientAPI.CollectorToken = c.Monitoring.CollectorToken
	}
	if err := httpapi.RegisterClientRoutes(mux, clientAPI); err != nil {
		return err
	}
	mcpArtifacts := mcpaccess.NewExportArtifactStore(mcpaccess.ExportArtifactTTL, mcpaccess.ExportArtifactMaxEntries)
	if err := registerMCP(mux, c.MCP, mcptransport.Options{
		Authenticate: mcptransport.TokenAuthenticator{Store: authSvc.Accounts, Now: time.Now}.Authenticate,
		Resources:    mcpArtifacts,
		Backend: &mcptransport.NodeBackend{
			Store: store, Admin: adminStore, Auth: authSvc, Registry: reg,
			Freshness: freshness, ClientAPI: clientAPI, NodeID: id, ClusterID: c.Cluster,
		},
		Audit: func(ctx context.Context, actorID, action, outcome, detail string) error {
			return authSvc.Accounts.RecordAudit(ctx, accounts.AuditEvent{ActorID: actorID, Action: action, Outcome: outcome, Detail: detail})
		},
	}); err != nil {
		return err
	}
	mux.HandleFunc("POST /admin/v1/discovery", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		var body struct {
			Payload   []byte `json:"payload"`
			Signature []byte `json:"signature"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || len(body.Payload) == 0 || len(body.Signature) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var d httpapi.Directory
		if json.Unmarshal(body.Payload, &d) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := directory.Publish(d, body.Signature); err != nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("/", httpapi.WithCatalogOperations(api, users, readAuth))
	if err := httpapi.RegisterUserWrites(mux, users); err != nil {
		return err
	}
	if err := httpapi.RegisterSignedUserReads(mux, users, id, verifier, authSvc); err != nil {
		return err
	}
	httpapi.RegisterExport(mux, id, store, verifier, gate, authSvc)
	mux.HandleFunc("GET /admin/v1/confirmed/{owner}/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		owner := r.PathValue("owner")
		if _, err := reg.ResolveOwner(r.Context(), owner); err != nil {
			w.WriteHeader(403)
			return
		}
		profile, err := store.Confirmed(r.Context(), owner, r.PathValue("id"))
		if errors.Is(err, storage.ErrNotFound) {
			w.WriteHeader(404)
			return
		}
		if err != nil {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(profile)
	})
	mux.HandleFunc("GET /admin/v1/audit/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id := r.PathValue("id")
		if len(id) > 128 {
			w.WriteHeader(400)
			return
		}
		var after int64
		if raw := r.URL.Query().Get("after"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 {
				w.WriteHeader(400)
				return
			}
			after = n
		}
		entries, err := store.Audit(r.Context(), id, after, 100)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(entries)
	})
	mux.HandleFunc("GET /admin/v1/trust/challenge", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintln(w, freshness.Challenge())
	})
	mux.HandleFunc("GET /admin/v1/trust/grants/export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		events, err := reg.GrantHistory(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(events)
	})
	mux.HandleFunc("GET /ready/trust", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if freshness.RequireFresh(r.Context()) != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /admin/v1/trust/checkpoint", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/jose" {
			w.WriteHeader(415)
			return
		}
		token, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		if err := freshness.Accept(r.Context(), strings.TrimSpace(string(token))); err != nil {
			if errors.Is(err, trust.ErrStale) {
				w.WriteHeader(409)
			} else {
				w.WriteHeader(403)
			}
			return
		}
		_ = adminStore.ResolveAppliedAuthorityEvent(r.Context(), strings.TrimSpace(string(token)))
		w.WriteHeader(204)
	})
	if err := httpapi.RegisterOperatorRegistrations(mux, authSvc, freshness.RequireFresh, func(r *http.Request) bool {
		return auth.AuthorizeOperation(r.Context(), r, "") == nil
	}); err != nil {
		return err
	}
	if err := httpapi.RegisterOperatorTelegramLink(mux, authSvc, func(r *http.Request) bool {
		return auth.AuthorizeOperation(r.Context(), r, "") == nil
	}); err != nil {
		return err
	}
	if err := httpapi.RegisterOperatorTelegramLogin(mux, authSvc, func(r *http.Request) bool {
		return auth.AuthorizeOperation(r.Context(), r, "") == nil
	}); err != nil {
		return err
	}
	if err := httpapi.RegisterOperatorMCPConfirmationsWithOptions(mux, authSvc, freshness.RequireFresh, func(r *http.Request) bool {
		return auth.AuthorizeOperation(r.Context(), r, "") == nil
	}, httpapi.OperatorMCPOptions{ExportGate: gate, Artifacts: mcpArtifacts}); err != nil {
		return err
	}
	applyEvent := func(apply func(context.Context, string) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Content-Type") != "application/jose" {
				w.WriteHeader(415)
				return
			}
			token, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
			if err != nil {
				w.WriteHeader(400)
				return
			}
			if err := apply(r.Context(), strings.TrimSpace(string(token))); err != nil {
				switch {
				case errors.Is(err, trust.ErrUnauthorized):
					w.WriteHeader(403)
				case errors.Is(err, catalog.ErrEpoch), errors.Is(err, trust.ErrMissingGrantEvent), errors.Is(err, trust.ErrGrantEventConflict), errors.Is(err, trust.ErrMissingNodeEvent), errors.Is(err, trust.ErrNodeEventConflict):
					w.WriteHeader(409)
				default:
					w.WriteHeader(500)
				}
				return
			}
			events.checkLocal()
			w.WriteHeader(204)
		}
	}
	mux.HandleFunc("POST /admin/v1/catalog/epoch", applyEvent(users.ApplyEpoch))
	mux.HandleFunc("POST /admin/v1/catalog/reconcile", applyEvent(users.ConfirmOwner))
	mux.HandleFunc("GET /admin/v1/catalog/epoch", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		owner, epoch, err := users.Current(r.Context())
		if err != nil {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"owner_id": owner, "epoch": epoch})
	})
	mux.HandleFunc("POST /admin/v1/membership", applyEvent(reg.ApplyMembership))
	mux.HandleFunc("POST /admin/v1/grants", applyEvent(func(ctx context.Context, token string) error {
		if err := reg.ApplyGrantEvent(ctx, token); err != nil {
			return err
		}
		return adminStore.ResolveAppliedAuthorityEvent(ctx, token)
	}))
	mux.HandleFunc("POST /admin/v1/admin/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/jose" {
			w.WriteHeader(415)
			return
		}
		token, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		if err := adminStore.ApplyAuthorityEvent(r.Context(), strings.TrimSpace(string(token))); err != nil {
			switch {
			case errors.Is(err, trust.ErrUnauthorized), errors.Is(err, admin.ErrInvalid), errors.Is(err, admin.ErrForbidden):
				w.WriteHeader(403)
			case errors.Is(err, admin.ErrConflict):
				w.WriteHeader(409)
			case errors.Is(err, admin.ErrNotFound):
				w.WriteHeader(404)
			default:
				w.WriteHeader(503)
			}
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /live", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		_, e := store.Get(ctx, "health-check")
		if e != nil && !errors.Is(e, storage.ErrNotFound) {
			w.WriteHeader(503)
			return
		}
		if _, e := reg.PeerID(ctx, leaf); e != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	})
	runtimeReady := func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if _, err := gate.Capabilities(ctx); err != nil {
			w.WriteHeader(503)
			return
		}
		if _, err := gate.Observe(ctx, "health-check"); err != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}
	mux.HandleFunc("GET /ready/runtime", runtimeReady)
	// Public read-only readiness for local Probe/nginx without client certs:
	// empty 204/503 body reveals no runtime or trust internals.
	mux.HandleFunc("GET /healthz", runtimeReady)
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "avari_coordination_failed_cycles_total %d\n", failures.Load())
	})
	https := serverTLS.Clone()
	https.ClientAuth = tls.VerifyClientCertIfGiven
	https.ClientCAs = operators
	// ServeTLS also uses ReadHeaderTimeout to bound new handshakes.
	// Leave time for Shutdown to observe the connection closing.
	web := &http.Server{TLSConfig: https, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, Handler: authSvc.CORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if publicPath(r.URL.Path) {
			mux.ServeHTTP(w, r)
			return
		}
		if auth.AuthorizeOperation(r.Context(), r, "") != nil {
			if strings.HasPrefix(r.URL.Path, "/api/v1/") {
				if !authSvc.AuthorizeSessionRequest(w, r) {
					return
				}
			} else if !authSvc.AuthenticateSessionRequest(r) {
				w.WriteHeader(403)
				return
			}
		}
		mux.ServeHTTP(w, r)
	}))}
	a, err := net.Listen("tcp", c.HTTPS)
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := net.Listen("tcp", c.GRPC)
	if err != nil {
		return err
	}
	defer b.Close()

	done := make(chan error, 8)
	go func() { done <- web.ServeTLS(a, "", "") }()
	go func() { done <- rpc.Serve(b) }()
	go func() { done <- coord.Run(ctx, time.Second, func(error) { failures.Add(1) }) }()
	go func() { done <- users.Run(ctx, time.Second, func(error) { failures.Add(1) }) }()
	go func() { done <- users.Pull(ctx, time.Second, catalogPeers, func(error) { failures.Add(1) }) }()
	go func() {
		done <- users.PullReceipts(ctx, time.Second, catalogReceiptPeers, func(error) { failures.Add(1) })
	}()
	go func() {
		done <- users.PullPages(ctx, time.Second, catalogPagePeers, func(error) { failures.Add(1) })
	}()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				done <- nil
				return
			case <-ticker.C:
				if err := adminStore.ReconcileCascades(ctx); err != nil && ctx.Err() == nil {
					failures.Add(1)
				}
			}
		}
	}()
	log.Printf("node started HTTPS=%s gRPC=%s", c.HTTPS, c.GRPC)
	remaining := 8
	select {
	case <-ctx.Done():
	case err = <-done:
		remaining--
		if ctx.Err() != nil {
			err = nil
		}
	}
	cancel()
	rpc.Stop()
	shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if e := web.Shutdown(shutdown); e != nil {
		web.Close()
		err = errors.Join(err, e)
	}
	for range remaining {
		<-done
	}
	return err
}

// Stop serving with superseded credentials whether the event arrived from
// the offline operator or through peer replication.
type liveRegistry struct {
	registry *trust.SignedRegistry
	leaf     *x509.Certificate
	id       string
	cancel   context.CancelFunc
}

func (r liveRegistry) checkLocal() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if id, err := r.registry.PeerID(ctx, r.leaf); err != nil || id != r.id {
		r.cancel()
	}
}
func (r liveRegistry) ApplySigned(ctx context.Context, token string) error {
	if err := r.registry.ApplySigned(ctx, token); err != nil {
		return err
	}
	r.checkLocal()
	return nil
}

func authDBPath(dataDir string) string { return filepath.Join(dataDir, "auth.db") }

func mcpTokenTTL(c config) (time.Duration, error) {
	const defaultTTL = 90 * 24 * time.Hour
	if c.MCP == nil || c.MCP.TokenTTLDays == 0 {
		return defaultTTL, nil
	}
	if c.MCP.TokenTTLDays < 1 || c.MCP.TokenTTLDays > 365 {
		return 0, errors.New("MCP.token_ttl_days must be between 1 and 365")
	}
	return time.Duration(c.MCP.TokenTTLDays) * 24 * time.Hour, nil
}

func publicPath(path string) bool {
	return path == "/live" || path == "/healthz" || path == "/mcp/v1" || path == "/api/v1/node" || path == "/api/v1/discovery" || path == "/api/v1/operations/session-probe" || strings.HasPrefix(path, "/api/v1/auth/")
}

// registerMCP mounts the feature-flagged MCP endpoint. When disabled the
// route stays behind publicPath but always returns 404 and never exposes a
// bearer-authenticated handler.
func registerMCP(mux *http.ServeMux, cfg *mcpConfig, opts mcptransport.Options) error {
	if cfg != nil && cfg.Enabled {
		handler, err := mcptransport.NewHandler(opts)
		if err != nil {
			return err
		}
		mux.Handle("/mcp/v1", handler)
		return nil
	}
	mux.HandleFunc("/mcp/v1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
	})
	return nil
}

type readAuthorizer struct {
	operator operator
	sessions *httpapi.AuthService
}

type combinedOperationReader struct {
	primary httpapi.StatusReader
	admin   *admin.Store
}

func (r combinedOperationReader) OperationStatus(ctx context.Context, id string) (string, error) {
	status, err := r.primary.OperationStatus(ctx, id)
	if err == nil {
		return status, nil
	}
	if !errors.Is(err, storage.ErrNotFound) {
		return "", err
	}
	status, aerr := r.admin.OperationStatus(ctx, id)
	if errors.Is(aerr, admin.ErrNotFound) {
		return "", storage.ErrNotFound
	}
	return status, aerr
}

func (r combinedOperationReader) OperationResult(ctx context.Context, id string) (string, json.RawMessage, error) {
	if status, result, err := r.admin.OperationResult(ctx, id); err == nil {
		return status, result, nil
	} else if !errors.Is(err, admin.ErrNotFound) {
		return "", nil, err
	}
	status, err := r.primary.OperationStatus(ctx, id)
	if errors.Is(err, storage.ErrNotFound) {
		return "", nil, storage.ErrNotFound
	}
	return status, nil, err
}

func (r readAuthorizer) AuthorizeOperation(ctx context.Context, req *http.Request, id string) error {
	if r.operator.AuthorizeOperation(ctx, req, id) == nil {
		return nil
	}
	if r.sessions != nil && r.sessions.AuthenticateSessionRequest(req) {
		return nil
	}
	return trust.ErrUnauthorized
}

func buildAuthService(c config, path, nodeID string) (*httpapi.AuthService, error) {
	store, err := accounts.Open(path)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*httpapi.AuthService, error) { store.Close(); return nil, err }
	if c.Auth != nil {
		for _, a := range c.Auth.Accounts {
			existing, err := store.FindByActor(context.Background(), a.ActorID)
			if errors.Is(err, accounts.ErrNotFound) {
				if err := store.Create(context.Background(), accounts.Account{ActorID: a.ActorID, Login: a.Login, PasswordHash: a.PasswordHash, Role: trust.NormalizeRole(a.Role), TelegramUserID: a.TelegramUserID}); err != nil {
					return fail(err)
				}
				continue
			}
			if err != nil {
				return fail(err)
			}
			if a.PasswordHash != "" && existing.PasswordHash != a.PasswordHash {
				if err := store.SetPasswordHash(context.Background(), a.ActorID, a.PasswordHash); err != nil {
					return fail(err)
				}
			}
			if a.TelegramUserID > 0 && existing.TelegramUserID != a.TelegramUserID {
				if err := store.BindTelegram(context.Background(), a.ActorID, a.TelegramUserID); err != nil {
					return fail(err)
				}
			}
		}
	}
	sessions, err := session.OpenSQLite(filepath.Join(filepath.Dir(path), "sessions.db"))
	if err != nil {
		return fail(err)
	}
	manager, err := session.NewManager(session.Config{ClusterID: c.Cluster, NodeID: nodeID, IdleTTL: 30 * time.Minute, AbsoluteTTL: 8 * time.Hour, Store: sessions})
	if err != nil {
		return fail(err)
	}
	svc := &httpapi.AuthService{Accounts: store, Sessions: manager, Origins: map[string]struct{}{}, IdleTTL: 30 * time.Minute, AbsoluteTTL: 8 * time.Hour}
	if c.Auth != nil {
		for _, o := range c.Auth.TrustedOrigins {
			if o != "" {
				svc.Origins[o] = struct{}{}
			}
		}
		if c.Auth.TMA != nil {
			pub, err := tma.ParsePublicKey(c.Auth.TMA.PublicKey)
			if err != nil {
				return fail(err)
			}
			maxAge := 5 * time.Minute
			if c.Auth.TMA.MaxAge != "" {
				maxAge, err = time.ParseDuration(c.Auth.TMA.MaxAge)
				if err != nil || maxAge <= 0 {
					return fail(errors.New("invalid TMA MaxAge"))
				}
			}
			svc.TMA = &tma.Verifier{BotID: c.Auth.TMA.BotID, PublicKey: pub, MaxAge: maxAge}
			if c.Auth.TMA.FallbackURL != "" {
				fpub, err := tma.ParsePublicKey(c.Auth.TMA.FallbackPublicKey)
				if err != nil {
					return fail(err)
				}
				svc.Fallback = &tma.FallbackClient{URL: c.Auth.TMA.FallbackURL, PublicKey: fpub, MaxAge: maxAge}
			}
		}
		if c.Auth.Passkey != nil && c.Auth.Passkey.RPID != "" {
			origins := c.Auth.Passkey.Origins
			if len(origins) == 0 {
				for o := range svc.Origins {
					origins = append(origins, o)
				}
			}
			pm, err := passkey.New(store, c.Auth.Passkey.RPID, origins, time.Now)
			if err != nil {
				return fail(err)
			}
			svc.Passkeys = pm
		}
	}
	return svc, nil
}
