// Package hy2runtime implements the local Direct Hysteria 2 adapter.
package hy2runtime

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascaderuntime"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/apernet/hysteria/core/v2/server"
	_ "modernc.org/sqlite"
)

var ErrState = errors.New("invalid or unavailable Hy2 state")

type Config struct {
	Owner            string
	Listen, Endpoint netip.AddrPort
	ServerName       string
	Certificate      tls.Certificate
	Routes           []netip.Prefix
	Router           cascaderuntime.Router
	ServiceToken     string
}
type record struct {
	Profile profiles.Profile
	Token   string
}
type Gate struct {
	mu      sync.Mutex
	db      *sql.DB
	lock    *os.File
	vault   cipher.AEAD
	cfg     Config
	leaf    *x509.Certificate
	access  *access
	active  map[string]string
	server  server.Server
	stopped atomic.Bool
}

func (g *Gate) Protocols() []string { return []string{"hy2"} }
func Open(path string, key []byte, c Config) (*Gate, error) {
	if !filepath.IsAbs(path) || len(key) != 32 || c.Owner == "" || !c.Listen.IsValid() || !c.Endpoint.IsValid() || c.Endpoint.Port() == 0 || c.Endpoint.Addr().IsUnspecified() || c.ServerName == "" || len(c.Certificate.Certificate) == 0 || len(c.Routes) == 0 {
		return nil, ErrState
	}
	for _, r := range c.Routes {
		if !r.IsValid() || r != r.Masked() || r.Bits() == 0 {
			return nil, ErrState
		}
	}
	leaf, e := x509.ParseCertificate(c.Certificate.Certificate[0])
	if e != nil || leaf.VerifyHostname(c.ServerName) != nil || c.Certificate.PrivateKey == nil {
		return nil, ErrState
	}
	lock, e := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, e
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lock.Close()
		return nil, ErrState
	}
	db, e := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if e != nil {
		lock.Close()
		return nil, e
	}
	db.SetMaxOpenConns(1)
	g := &Gate{cfg: c, db: db, lock: lock, leaf: leaf, active: map[string]string{}, access: &access{routes: append([]netip.Prefix(nil), c.Routes...), tokens: map[[32]byte]string{}, sessions: map[string]map[*flow]struct{}{}, router: c.Router}}
	if c.ServiceToken != "" {
		g.access.enable(c.ServiceToken)
	}
	ok := false
	defer func() {
		if !ok {
			g.Close()
		}
	}()
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	g.vault, e = cipher.NewGCMWithRandomNonce(block)
	if e != nil {
		return nil, e
	}
	if e = g.init(); e != nil {
		return nil, e
	}
	if e = g.Recover(context.Background()); e != nil {
		return nil, e
	}
	conn, e := net.ListenUDP("udp", net.UDPAddrFromAddrPort(c.Listen))
	if e != nil {
		return nil, e
	}
	g.server, e = server.NewServer(&server.Config{Conn: conn, TLSConfig: server.TLSConfig{Certificates: []tls.Certificate{c.Certificate}}, Authenticator: g.access, TrafficLogger: g.access, Outbound: g.access})
	if e != nil {
		conn.Close()
		return nil, ErrState
	}
	go func() {
		_ = g.server.Serve()
		g.stopped.Store(true)
	}()
	ok = true
	return g, nil
}
func (g *Gate) init() error {
	_, e := g.db.Exec(`PRAGMA synchronous=FULL;
 CREATE TABLE IF NOT EXISTS metadata (id INTEGER PRIMARY KEY, check_key BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS profiles (id TEXT PRIMARY KEY, data BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS operations (id TEXT PRIMARY KEY, profile BLOB NOT NULL);`)
	if e != nil {
		return e
	}
	// Do not silently grant existing credentials access to a new route set.
	binding, err := json.Marshal([]any{"hy2-v1", g.cfg.Owner, g.cfg.ServerName, g.cfg.Endpoint.String(), g.access.routes})
	if err != nil {
		return ErrState
	}
	if _, e = g.db.Exec("INSERT OR IGNORE INTO metadata VALUES(1,?)", g.vault.Seal(nil, nil, nil, binding)); e != nil {
		return e
	}
	var sealed []byte
	if e = g.db.QueryRow("SELECT check_key FROM metadata WHERE id=1").Scan(&sealed); e != nil {
		return e
	}
	if _, e = g.vault.Open(nil, nil, sealed, binding); e != nil {
		return ErrState
	}
	return nil
}
func (g *Gate) Close() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stopped.Store(true)
	for _, id := range g.active {
		g.access.disable(id)
	}
	if g.server != nil {
		g.server.Close()
	}
	return errors.Join(g.db.Close(), g.lock.Close())
}
func (g *Gate) healthy() bool {
	now := time.Now()
	return !g.stopped.Load() && !now.Before(g.leaf.NotBefore) && now.Before(g.leaf.NotAfter)
}
func (g *Gate) decode(id string, sealed []byte) (record, error) {
	data, e := g.vault.Open(nil, nil, sealed, []byte(id))
	if e != nil {
		return record{}, ErrState
	}
	defer clear(data)
	var r record
	if json.Unmarshal(data, &r) != nil || r.Profile.OwnerID != g.cfg.Owner || r.Profile.ID != id || r.Profile.Protocol != "hy2" || !r.Profile.ValidConfirmed() || r.Profile.Revoked != (r.Token == "") {
		return record{}, ErrState
	}
	return r, nil
}
func (g *Gate) load(ctx context.Context, id string) (record, error) {
	var data []byte
	if e := g.db.QueryRowContext(ctx, "SELECT data FROM profiles WHERE id=?", id).Scan(&data); e != nil {
		return record{}, e
	}
	return g.decode(id, data)
}
func (g *Gate) apply(r record) {
	id := r.Profile.ID
	if old, ok := g.active[id]; ok {
		g.access.disable(old)
		delete(g.active, id)
	}
	if !r.Profile.Revoked && !r.Profile.Blocked {
		g.active[id] = g.access.enable(r.Token)
	}
}
func (g *Gate) Recover(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.healthy() {
		for profile, id := range g.active {
			g.access.disable(id)
			delete(g.active, profile)
		}
		return ErrState
	}
	rows, e := g.db.QueryContext(ctx, "SELECT id,data FROM profiles")
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var data []byte
		if e = rows.Scan(&id, &data); e != nil {
			return e
		}
		r, e := g.decode(id, data)
		if e != nil {
			return e
		}
		if !g.matches(r) {
			g.apply(r)
		}
	}
	return rows.Err()
}
func (g *Gate) matches(r record) bool {
	id, ok := g.active[r.Profile.ID]
	if r.Profile.Revoked || r.Profile.Blocked {
		return !ok
	}
	valid, actual := g.access.Authenticate(nil, r.Token, 0)
	return ok && valid && actual == id
}
func (g *Gate) Ensure(ctx context.Context, id string, p profiles.Profile) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.healthy() || id == "" || p.OwnerID != g.cfg.Owner || p.Protocol != "hy2" || !p.ValidConfirmed() {
		return ErrState
	}
	var saved []byte
	e := g.db.QueryRowContext(ctx, "SELECT profile FROM operations WHERE id=?", id).Scan(&saved)
	if e == nil {
		var old profiles.Profile
		if json.Unmarshal(saved, &old) != nil {
			return ErrState
		}
		if old != p {
			return profiles.ErrOperationIDReuse
		}
		// A previous commit may have completed before transport publication.
		// Reconcile the latest durable generation, never the replayed payload.
		current, err := g.load(ctx, p.ID)
		if err != nil {
			return err
		}
		if !g.matches(current) {
			g.apply(current)
		}
		return nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	r, e := g.load(ctx, p.ID)
	var previous *profiles.Profile
	if e == nil {
		previous = &r.Profile
	} else if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	if profiles.ValidateTransition(id, previous, p) != nil {
		return ErrState
	}
	if p.Revoked {
		r.Token = ""
	} else if previous == nil || p.RotatedAt == p.Version {
		var b [32]byte
		if _, e = rand.Read(b[:]); e != nil {
			return e
		}
		r.Token = base64.RawURLEncoding.EncodeToString(b[:])
	}
	r.Profile = p
	raw, _ := json.Marshal(r)
	sealed := g.vault.Seal(nil, nil, raw, []byte(p.ID))
	clear(raw)
	tx, e := g.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "INSERT OR REPLACE INTO profiles VALUES(?,?)", p.ID, sealed); e != nil {
		return e
	}
	payload, _ := json.Marshal(p)
	if _, e = tx.ExecContext(ctx, "INSERT INTO operations VALUES(?,?)", id, payload); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	g.apply(r)
	return nil
}
func (g *Gate) Observe(ctx context.Context, id string) (*profiles.Profile, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.healthy() {
		return nil, ErrState
	}
	r, e := g.load(ctx, id)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil || !g.matches(r) {
		return nil, ErrState
	}
	return &r.Profile, nil
}
func (g *Gate) Export(ctx context.Context, p profiles.Profile) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, e := g.load(ctx, p.ID)
	if e != nil || !g.healthy() || p != r.Profile || p.Revoked || p.Blocked || !g.matches(r) {
		return nil, ErrState
	}
	return json.Marshal(map[string]any{"server": g.cfg.Endpoint.String(), "auth": r.Token, "tls": map[string]string{"sni": g.cfg.ServerName}})
}

// ProfileCount includes revoked records and excludes mutation history.
func (g *Gate) ProfileCount(ctx context.Context) (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var n int64
	err := g.db.QueryRowContext(ctx, "SELECT count(*) FROM profiles").Scan(&n)
	return n, err
}
