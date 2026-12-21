package mieruruntime

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/OstKost/avari-cluster/backend/internal/cascaderuntime"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"maps"
	_ "modernc.org/sqlite"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

var ErrState = errors.New("invalid or unavailable Mieru state")

type Config struct {
	Owner            string
	Listen, Endpoint netip.AddrPort
	Routes           []netip.Prefix
	Router           cascaderuntime.Router
	ServiceAuth      map[string]string
}
type record struct {
	Profile profiles.Profile
	Token   string
}
type Gate struct {
	mu     sync.Mutex
	db     *sql.DB
	lock   *os.File
	vault  cipher.AEAD
	cfg    Config
	tr     *transport
	active map[string]string
}

func (g *Gate) Protocols() []string { return []string{"mieru"} }
func Open(path string, key []byte, c Config) (*Gate, error) {
	if !filepath.IsAbs(path) || len(key) != 32 || c.Owner == "" || !c.Listen.IsValid() || !c.Endpoint.IsValid() || c.Endpoint.Port() == 0 || c.Endpoint.Addr().IsUnspecified() || c.Listen.Port() == 0 || len(c.Routes) == 0 {
		return nil, ErrState
	}
	c.Routes = append([]netip.Prefix(nil), c.Routes...)
	for _, r := range c.Routes {
		if !r.IsValid() || r != r.Masked() || r.Bits() == 0 {
			return nil, ErrState
		}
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
	g := &Gate{cfg: c, db: db, lock: lock, active: map[string]string{}}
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
	// Mux.Start requires at least one user. Exit-mode service auth is merged
	// into the user map; otherwise an ephemeral identity is cleared below.
	initialUsers := map[string]string{rand.Text(): rand.Text()}
	if len(c.ServiceAuth) > 0 {
		initialUsers = make(map[string]string, len(c.ServiceAuth))
		for k, v := range c.ServiceAuth {
			initialUsers[k] = v
		}
	}
	g.tr, e = listen(c.Listen, c.Routes, initialUsers, c.Router)
	if e != nil {
		return nil, e
	}
	g.tr.serviceAuth = c.ServiceAuth
	g.tr.replace(nil)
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
	binding, err := json.Marshal([]any{"mieru-v1", g.cfg.Owner, g.cfg.Endpoint.String(), g.cfg.Routes})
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
	if g.tr != nil {
		g.tr.close()
		g.tr = nil
	}
	return errors.Join(g.db.Close(), g.lock.Close())
}
func (g *Gate) healthy() bool { return g.tr != nil && !g.tr.stopped.Load() }
func (g *Gate) decode(id string, sealed []byte) (record, error) {
	data, e := g.vault.Open(nil, nil, sealed, []byte(id))
	if e != nil {
		return record{}, ErrState
	}
	defer clear(data)
	var r record
	if json.Unmarshal(data, &r) != nil || r.Profile.OwnerID != g.cfg.Owner || r.Profile.ID != id || r.Profile.Protocol != "mieru" || !r.Profile.ValidConfirmed() || r.Profile.Revoked != (r.Token == "") {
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
func (r record) name() string {
	digest := sha256.Sum256([]byte(r.Token))
	return base64.RawURLEncoding.EncodeToString(digest[:16])
}
func (g *Gate) Recover(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.healthy() {
		return ErrState
	}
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
			next[r.Profile.ID] = r.Token
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if !maps.Equal(next, g.active) {
		g.active = next
		g.publish(next)
	}
	return nil
}
func (g *Gate) publish(next map[string]string) {
	users := make(map[string]string, len(next))
	for _, token := range next {
		users[record{Token: token}.name()] = token
	}
	g.tr.replace(users)
}
func (g *Gate) matches(r record) bool {
	if r.Profile.Revoked || r.Profile.Blocked {
		return g.active[r.Profile.ID] == ""
	}
	g.tr.mu.Lock()
	defer g.tr.mu.Unlock()
	return g.active[r.Profile.ID] == r.Token && g.tr.users[r.name()] == r.Token
}
func (g *Gate) Ensure(ctx context.Context, id string, p profiles.Profile) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.healthy() || id == "" || p.OwnerID != g.cfg.Owner || p.Protocol != "mieru" || !p.ValidConfirmed() {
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
func (g *Gate) apply(r record) {
	p := r.Profile
	next := maps.Clone(g.active)
	delete(next, p.ID)
	if !p.Revoked && !p.Blocked {
		next[r.Profile.ID] = r.Token
	}
	g.publish(next)
	g.active = next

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
	return protojson.Marshal(&pb.ClientProfile{ProfileName: proto.String(p.ID), User: &pb.User{Name: proto.String(r.name()), Password: &r.Token}, Servers: []*pb.ServerEndpoint{{IpAddress: proto.String(g.cfg.Endpoint.Addr().String()), PortBindings: bindings(g.cfg.Endpoint)}}})
}

// ProfileCount includes revoked records and excludes mutation history.
func (g *Gate) ProfileCount(ctx context.Context) (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var n int64
	err := g.db.QueryRowContext(ctx, "SELECT count(*) FROM profiles").Scan(&n)
	return n, err
}
