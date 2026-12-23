package awgruntime

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	_ "modernc.org/sqlite"
)

var ErrState = errors.New("invalid or conflicting runtime state")

type Config struct {
	Owner, ServerPublic string
	Endpoint            netip.AddrPort
	Pool                netip.Prefix
	Route               netip.Prefix `json:",omitzero"`
	FullTunnel          bool         `json:"full_tunnel,omitempty"`
	DNS                 string       `json:"-"`
}

// DirectRouter installs source-based routing exceptions for AWG Direct
// profiles on the shared client-facing interface. Profiles routed through the
// cascade keep the default fail-closed cascade classification.
type DirectRouter interface {
	SetDirectPeers(ctx context.Context, addrs []string) error
}

type Gate struct {
	mu           sync.Mutex
	db           *sql.DB
	lock         *os.File
	vault        cipher.AEAD
	cfg          Config
	device       Device
	direct       DirectRouter
	directSynced bool
	directAddrs  []string
}
type record struct {
	Profile      profiles.Profile
	Addr, Public string
	Secret       []byte
	Retired      []string `json:",omitempty"`
}

func Open(path string, key []byte, c Config, device Device) (*Gate, error) {
	if !filepath.IsAbs(path) || len(key) != 32 || device == nil || c.Owner == "" || !validKey(c.ServerPublic) || !c.Endpoint.IsValid() || c.Endpoint.Port() == 0 || c.Endpoint.Addr().Zone() != "" || !c.Pool.Addr().Is4() || c.Pool.Bits() != 24 || c.Pool != c.Pool.Masked() {
		return nil, ErrState
	}
	if c.Route.IsValid() && (!c.Route.Addr().Is4() || c.Route.Bits() == 0 || c.Route != c.Route.Masked() || c.Route.Overlaps(c.Pool) || c.Route.Contains(c.Endpoint.Addr().Unmap()) || !c.Route.Addr().IsGlobalUnicast()) {
		return nil, ErrState
	}
	if c.FullTunnel && c.Route.IsValid() {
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
	block, e := aes.NewCipher(key)
	if e != nil {
		lock.Close()
		return nil, e
	}
	vault, e := cipher.NewGCMWithRandomNonce(block)
	if e != nil {
		lock.Close()
		return nil, e
	}
	db, e := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if e != nil {
		lock.Close()
		return nil, e
	}
	g := &Gate{db: db, lock: lock, vault: vault, cfg: c, device: device}
	if router, ok := device.(DirectRouter); ok {
		g.direct = router
	}
	db.SetMaxOpenConns(1)
	if e = g.init(); e != nil {
		g.Close()
		return nil, e
	}
	return g, nil
}
func (g *Gate) Close() error {
	if g.direct != nil && g.directSynced {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = g.direct.SetDirectPeers(ctx, nil)
		cancel()
	}
	return errors.Join(g.db.Close(), g.lock.Close())
}
func (g *Gate) init() error {
	_, e := g.db.Exec(`PRAGMA synchronous=FULL;
 CREATE TABLE IF NOT EXISTS metadata(id INTEGER PRIMARY KEY, check_key BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS clients(id TEXT PRIMARY KEY,slot INTEGER UNIQUE NOT NULL,data BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS mutations(id TEXT PRIMARY KEY,profile BLOB NOT NULL);
`)
	if e != nil {
		return e
	}
	aad, _ := json.Marshal(g.cfg)
	_, e = g.db.Exec("INSERT OR IGNORE INTO metadata VALUES(1,?)", g.vault.Seal(nil, nil, nil, aad))
	if e != nil {
		return e
	}
	var check []byte
	if e = g.db.QueryRow("SELECT check_key FROM metadata WHERE id=1").Scan(&check); e != nil {
		return e
	}
	if _, e = g.vault.Open(nil, nil, check, aad); e != nil {
		return ErrState
	}
	return nil
}
func (g *Gate) load(ctx context.Context, id string) (record, error) {
	var raw []byte
	var r record
	e := g.db.QueryRowContext(ctx, "SELECT data FROM clients WHERE id=?", id).Scan(&raw)
	if e != nil {
		return r, e
	}
	if json.Unmarshal(raw, &r) != nil || r.Profile.ID != id || r.Profile.OwnerID != g.cfg.Owner {
		return record{}, ErrState
	}
	return r, nil
}
func aad(r record) []byte { r.Secret = nil; b, _ := json.Marshal(r); return b }
func (g *Gate) Ensure(ctx context.Context, id string, p profiles.Profile) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if id == "" || p.OwnerID != g.cfg.Owner || p.Protocol != "awg" || p.ID == "" || !p.ValidConfirmed() {
		return ErrState
	}
	var saved []byte
	err := g.db.QueryRowContext(ctx, "SELECT profile FROM mutations WHERE id=?", id).Scan(&saved)
	if err == nil {
		var prev profiles.Profile
		if json.Unmarshal(saved, &prev) != nil {
			return ErrState
		}
		if prev != p {
			return profiles.ErrOperationIDReuse
		}
		return g.sync(ctx, true)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	r, err := g.load(ctx, p.ID)
	create := errors.Is(err, sql.ErrNoRows)
	if err != nil && !create {
		return err
	}
	var prev *profiles.Profile
	var oldSecret []byte
	if !create {
		prev = &r.Profile
		oldSecret, err = g.vault.Open(nil, nil, r.Secret, aad(r))
		if err != nil {
			return ErrState
		}
		defer clear(oldSecret)
	}
	cmd := profiles.Command{OwnerID: p.OwnerID, OperationID: id, ProfileID: p.ID, Protocol: p.Protocol, Route: p.Route, Kind: profiles.Create}
	if !create {
		cmd.ExpectedVersion = r.Profile.Version
		switch {
		case p.Revoked:
			cmd.Kind = profiles.Revoke
		case p.Blocked && !r.Profile.Blocked:
			cmd.Kind = profiles.Block
		case !p.Blocked && r.Profile.Blocked:
			cmd.Kind = profiles.Unblock
		case p.RotatedAt == p.Version:
			cmd.Kind = profiles.Rotate
		default:
			return ErrState
		}
	}
	next, e := profiles.Decide(g.cfg.Owner, prev, cmd)
	if e != nil || next != p {
		return ErrState
	}
	rotated := !create && cmd.Kind == profiles.Rotate
	if rotated {
		r.Retired = append(r.Retired, r.Public)
	}
	var slot int
	if create {
		if err = g.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(slot),1)+1 FROM clients").Scan(&slot); err != nil {
			return err
		}
		if slot > 254 {
			return ErrState
		}
		ip := g.cfg.Pool.Addr().As4()
		ip[3] = byte(slot)
		r.Addr = netip.AddrFrom4(ip).String() + "/32"
	}
	var secret []byte
	switch {
	case p.Revoked:
		secret = nil
	case create || rotated:
		k, e := ecdh.X25519().GenerateKey(rand.Reader)
		if e != nil {
			return e
		}
		secret = k.Bytes()
		secret[0] &= 248
		secret[31] &= 127
		secret[31] |= 64
		r.Public = base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
		defer clear(secret)
	default:
		secret = append([]byte(nil), oldSecret...)
		defer clear(secret)
	}
	r.Profile = p
	r.Secret = g.vault.Seal(nil, nil, secret, aad(r))
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	raw, _ := json.Marshal(r)
	if create {
		_, err = tx.ExecContext(ctx, "INSERT INTO clients VALUES(?,?,?)", p.ID, slot, raw)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE clients SET data=? WHERE id=?", raw, p.ID)
	}
	if err != nil {
		return err
	}
	raw, _ = json.Marshal(p)
	if _, err = tx.ExecContext(ctx, "INSERT INTO mutations VALUES(?,?)", id, raw); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return g.sync(ctx, true)
}

// A committed intent survives an interrupted device update. Never remove a
// peer not created by this writer. Remove retired keys before adding new ones.
func (g *Gate) sync(ctx context.Context, repair bool) error {
	wanted := map[string]string{}
	managed := map[string]bool{}
	var direct []string
	rows, e := g.db.QueryContext(ctx, "SELECT id,slot,data FROM clients")
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var r record
		var id string
		var slot int
		if rows.Scan(&id, &slot, &raw) != nil || json.Unmarshal(raw, &r) != nil {
			return ErrState
		}
		ip := g.cfg.Pool.Addr().As4()
		ip[3] = byte(slot)
		if slot < 2 || slot > 254 || r.Addr != netip.AddrFrom4(ip).String()+"/32" || r.Profile.ID != id || r.Profile.OwnerID != g.cfg.Owner || r.Profile.Protocol != "awg" || !r.Profile.ValidConfirmed() || managed[r.Public] || !validKey(r.Public) {
			return ErrState
		}
		managed[r.Public] = true
		// Authenticate stored intent before restoring access after a restart.
		secret, err := g.vault.Open(nil, nil, r.Secret, aad(r))
		length := len(secret)
		clear(secret)
		if err != nil || r.Profile.Revoked && length != 0 || !r.Profile.Revoked && length != 32 {
			return ErrState
		}
		// Retired keys are authenticated as part of the sealed record's AAD.
		for _, key := range r.Retired {
			if managed[key] || !validKey(key) {
				return ErrState
			}
			managed[key] = true
		}
		if !r.Profile.Revoked && !r.Profile.Blocked {
			wanted[r.Public] = r.Addr
			if strings.EqualFold(r.Profile.Route, "Direct") {
				if addr, err := netip.ParsePrefix(r.Addr); err == nil && addr.Addr().Is4() {
					direct = append(direct, addr.Addr().String())
				}
			}
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	slices.Sort(direct)
	direct = slices.Compact(direct)
	if err := g.syncDirect(ctx, direct); err != nil {
		return err
	}
	actual, e := g.device.Peers(ctx)
	if e != nil {
		return e
	}
	if maps.Equal(actual, wanted) {
		return nil
	}
	if !repair {
		return ErrDevice
	}
	// Drift prevents adding access, but must not block a verified revocation.
	foreign := false
	for key := range actual {
		if !managed[key] {
			foreign = true
			continue
		}
		if _, ok := wanted[key]; !ok {
			if e = g.device.Set(ctx, key, ""); e != nil {
				return e
			}
		}
	}
	if foreign {
		return ErrDevice
	}
	for key, addr := range wanted {
		if actual[key] != addr {
			if e = g.device.Set(ctx, key, addr); e != nil {
				return e
			}
		}
	}
	actual, e = g.device.Peers(ctx)
	if e != nil || !maps.Equal(actual, wanted) {
		return ErrDevice
	}
	return nil
}

func (g *Gate) syncDirect(ctx context.Context, addrs []string) error {
	if g.direct == nil {
		return nil
	}
	if g.directSynced && slices.Equal(g.directAddrs, addrs) {
		return nil
	}
	if err := g.direct.SetDirectPeers(ctx, addrs); err != nil {
		return ErrDevice
	}
	g.directAddrs = slices.Clone(addrs)
	g.directSynced = true
	return nil
}

func (g *Gate) Recover(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.sync(ctx, true)
}
func (g *Gate) Observe(ctx context.Context, id string) (*profiles.Profile, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e := g.sync(ctx, false); e != nil {
		return nil, e
	}
	r, e := g.load(ctx, id)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	return &r.Profile, nil
}
func (g *Gate) Export(ctx context.Context, p profiles.Profile) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, e := g.load(ctx, p.ID)
	if e != nil || r.Profile != p || p.Revoked || p.Blocked || g.sync(ctx, false) != nil {
		return nil, ErrState
	}
	secret, e := g.vault.Open(nil, nil, r.Secret, aad(r))
	if e != nil {
		return nil, ErrState
	}
	defer clear(secret)
	routes := g.cfg.Pool.String()
	dns := ""
	if g.cfg.FullTunnel {
		routes = "0.0.0.0/0"
		resolvers := g.cfg.DNS
		if resolvers == "" {
			resolvers = "1.1.1.1, 1.0.0.1"
		}
		dns = "DNS = " + resolvers + "\n"
	} else if g.cfg.Route.IsValid() {
		routes += ", " + g.cfg.Route.String()
	}
	return fmt.Appendf(nil, `[Interface]
PrivateKey = %s
Address = %s
%sJc = 4
Jmin = 40
Jmax = 70
S1 = 16
S2 = 32
H1 = 101
H2 = 102
H3 = 103
H4 = 104

[Peer]
PublicKey = %s
Endpoint = %s
AllowedIPs = %s
PersistentKeepalive = 25
`, base64.StdEncoding.EncodeToString(secret), r.Addr, dns, g.cfg.ServerPublic, g.cfg.Endpoint, routes), nil
}

func (*Gate) Protocols() []string { return []string{"awg"} }

// ProfileCount includes revoked records and excludes mutation history.
func (g *Gate) ProfileCount(ctx context.Context) (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var n int64
	err := g.db.QueryRowContext(ctx, "SELECT count(*) FROM clients").Scan(&n)
	return n, err
}
