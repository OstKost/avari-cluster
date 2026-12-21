package vlessruntime

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	_ "modernc.org/sqlite"
)

var ErrState = errors.New("invalid or unavailable VLESS state")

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
	tr      *engine
	binding string
}

func (g *Gate) Protocols() []string { return []string{"vless"} }
func Open(path string, key []byte, c Config) (*Gate, error) {
	if !filepath.IsAbs(path) || len(key) != 32 || c.Owner == "" {
		return nil, ErrState
	}
	data, err := c.serverJSON(nil)
	if err != nil {
		return nil, ErrState
	}
	clear(data)
	c.Routes = append([]netip.Prefix(nil), c.Routes...)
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
	g := &Gate{cfg: c, db: db, lock: lock}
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
	binding, err := json.Marshal([]any{"vless-v1", g.cfg.Owner, g.cfg.Reality, g.cfg.Target, g.cfg.Routes})
	if err != nil {
		return ErrState
	}
	g.binding = string(binding)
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
	return errors.Join(g.stop(), g.db.Close(), g.lock.Close())
}
func (g *Gate) stop() error {
	if g.tr == nil {
		return nil
	}
	tr := g.tr
	g.tr = nil
	return tr.close()
}
func (g *Gate) aad(kind, id string) []byte { return []byte(g.binding + "\x00" + kind + "\x00" + id) }
func (g *Gate) decode(id string, sealed []byte) (record, error) {
	data, e := g.vault.Open(nil, nil, sealed, g.aad("profile", id))
	if e != nil {
		return record{}, ErrState
	}
	defer clear(data)
	var r record
	if json.Unmarshal(data, &r) != nil || r.Profile.OwnerID != g.cfg.Owner || r.Profile.ID != id || r.Profile.Protocol != "vless" || !r.Profile.ValidConfirmed() || r.Profile.Revoked != (r.Token == "") {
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

// Recover validates all durable intents before permitting traffic. A
// healthy generation is left running so periodic recovery preserves streams.
func (g *Gate) Recover(ctx context.Context) (err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	defer func() {
		if err != nil {
			_ = g.stop()
		}
	}()
	rows, e := g.db.QueryContext(ctx, "SELECT id,data FROM profiles")
	if e != nil {
		return e
	}
	defer rows.Close()
	next := map[string]string{}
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
		if !r.Profile.Revoked && !r.Profile.Blocked {
			next[id] = r.Token
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if g.tr != nil && g.tr.exact(next) {
		return nil
	}
	if e = g.stop(); e != nil {
		return e
	}
	g.tr, e = openCore(g.cfg)
	if e != nil {
		return e
	}
	for name, token := range next {
		if e = g.tr.replace(name, token); e != nil {
			return e
		}
	}
	if !g.tr.exact(next) {
		return ErrState
	}
	return nil
}
func (s *engine) exact(next map[string]string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx := context.Background()
	if s.closed || int(s.users.GetUsersCount(ctx)) != len(next) {
		return false
	}
	for name, id := range next {
		if !same(s.users.GetUser(ctx, profileHandle(name)), id) {
			return false
		}
	}
	return true
}
func (g *Gate) matches(r record) bool {
	if g.tr == nil {
		return false
	}
	if r.Profile.Revoked || r.Profile.Blocked {
		return g.tr.matches(r.Profile.ID, "")
	}
	return g.tr.matches(r.Profile.ID, r.Token)
}
func (g *Gate) Ensure(ctx context.Context, id string, p profiles.Profile) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.tr == nil || id == "" || p.OwnerID != g.cfg.Owner || p.Protocol != "vless" || !p.ValidConfirmed() {
		return ErrState
	}
	var saved []byte
	e := g.db.QueryRowContext(ctx, "SELECT profile FROM operations WHERE id=?", id).Scan(&saved)
	if e == nil {
		saved, e = g.vault.Open(nil, nil, saved, g.aad("operation", id))
		if e != nil {
			return ErrState
		}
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
			return g.apply(current)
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
		r.Token, e = newCredential()
		if e != nil {
			return e
		}
		if _, e = g.cfg.Reality.URI(p.ID, r.Token); e != nil {
			return e
		}

	}
	r.Profile = p
	raw, _ := json.Marshal(r)
	sealed := g.vault.Seal(nil, nil, raw, g.aad("profile", p.ID))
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
	if _, e = tx.ExecContext(ctx, "INSERT INTO operations VALUES(?,?)", id, g.vault.Seal(nil, nil, payload, g.aad("operation", id))); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		_ = g.stop()
		return e
	}
	return g.apply(r)
}
func (g *Gate) apply(r record) error {
	if g.tr == nil {
		return ErrState
	}
	token := r.Token
	if r.Profile.Revoked || r.Profile.Blocked {
		token = ""
	}
	if e := g.tr.replace(r.Profile.ID, token); e != nil {
		_ = g.stop()
		return ErrState
	}
	return nil
}
func (g *Gate) Observe(ctx context.Context, id string) (*profiles.Profile, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.tr == nil {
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
	if e != nil || g.tr == nil || p != r.Profile || p.Revoked || p.Blocked || !g.matches(r) {
		return nil, ErrState
	}
	uri, e := g.cfg.Reality.URI(p.ID, r.Token)
	if e != nil {
		return nil, ErrState
	}
	return []byte(uri), nil
}

// ProfileCount includes revoked records and excludes mutation history.
func (g *Gate) ProfileCount(ctx context.Context) (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var n int64
	err := g.db.QueryRowContext(ctx, "SELECT count(*) FROM profiles").Scan(&n)
	return n, err
}
