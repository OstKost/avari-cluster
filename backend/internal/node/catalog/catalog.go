// Package catalog stores identity metadata at the Catalog Owner. Callers must
// authorize commands and bind the requested epoch to each command before entering this layer.
package catalog

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/google/uuid"
)

type Catalog struct {
	db            *sql.DB
	cluster, node string
	operator      ed25519.PublicKey
}
type Import struct{ Source, LegacyID, Name string }
type User struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version int64  `json:"version"`
}

var (
	ErrConflict = errors.New("catalog conflict")
	ErrInvalid  = errors.New("invalid catalog input")
)

func Open(ctx context.Context, registry *trust.SignedRegistry, node string) (*Catalog, error) {
	db, cluster, operator, err := registry.NodeCatalogState()
	if err != nil {
		return nil, err
	}
	return openState(ctx, db, cluster, node, operator)
}
func openState(ctx context.Context, db *sql.DB, cluster, node string, operator ed25519.PublicKey) (*Catalog, error) {
	if !valid(cluster) || !valid(node) || len(operator) != ed25519.PublicKeySize {
		return nil, ErrInvalid
	}
	_, err := db.ExecContext(ctx, `
 CREATE TABLE IF NOT EXISTS catalog_epoch(singleton INTEGER PRIMARY KEY CHECK(singleton=1),cluster TEXT NOT NULL,operator BLOB NOT NULL,epoch INTEGER NOT NULL,token TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS catalog_users(
 id TEXT PRIMARY KEY NOT NULL, source TEXT NOT NULL, legacy TEXT NOT NULL,
 imported_name TEXT NOT NULL, name TEXT NOT NULL, version INTEGER NOT NULL,
 UNIQUE(source,legacy));
 CREATE TABLE IF NOT EXISTS catalog_tombstones(
 id TEXT PRIMARY KEY NOT NULL, version INTEGER NOT NULL);
 CREATE TRIGGER IF NOT EXISTS catalog_preserve_deleted BEFORE UPDATE ON catalog_users
 WHEN OLD.name='' OR EXISTS(SELECT 1 FROM catalog_tombstones WHERE id=OLD.id)
 BEGIN SELECT RAISE(ABORT,'deleted catalog user'); END;
 CREATE TABLE IF NOT EXISTS catalog_commands(
 operation TEXT PRIMARY KEY NOT NULL, owner TEXT NOT NULL, epoch INTEGER NOT NULL,
 envelope BLOB NOT NULL, status TEXT NOT NULL, user_id TEXT NOT NULL DEFAULT '', version INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE IF NOT EXISTS catalog_edits(
 operation TEXT PRIMARY KEY NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL, version INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS catalog_feed(
 seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL,
 name TEXT NOT NULL, version INTEGER NOT NULL, deleted INTEGER NOT NULL CHECK(deleted IN(0,1)));
 CREATE TABLE IF NOT EXISTS catalog_replica(
 owner TEXT NOT NULL, epoch INTEGER NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL,
 version INTEGER NOT NULL, deleted INTEGER NOT NULL CHECK(deleted IN(0,1)),
 PRIMARY KEY(owner,epoch,id));
 CREATE TABLE IF NOT EXISTS catalog_replica_state(
 owner TEXT NOT NULL, epoch INTEGER NOT NULL, cursor INTEGER NOT NULL,
 scan_head INTEGER NOT NULL, synced INTEGER NOT NULL,
 PRIMARY KEY(owner,epoch));
 CREATE TABLE IF NOT EXISTS catalog_owner_ready(
 owner TEXT NOT NULL, epoch INTEGER NOT NULL, PRIMARY KEY(owner,epoch));`)
	if err != nil {
		return nil, err
	}
	// Backfill projection history for catalogs created before projection replication.
	_, err = db.ExecContext(ctx, `INSERT INTO catalog_feed(id,name,version,deleted)
 SELECT u.id,
 CASE WHEN u.name='' OR EXISTS(SELECT 1 FROM catalog_tombstones t WHERE t.id=u.id) THEN '' ELSE u.name END,
 u.version,
 CASE WHEN u.name='' OR EXISTS(SELECT 1 FROM catalog_tombstones t WHERE t.id=u.id) THEN 1 ELSE 0 END
 FROM catalog_users u WHERE NOT EXISTS(SELECT 1 FROM catalog_feed f WHERE f.id=u.id) ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	// Existing epoch-1 owners predate the handoff confirmation marker.
	var epochToken string
	var epoch int64
	err = db.QueryRowContext(ctx, "SELECT token,epoch FROM catalog_epoch WHERE singleton=1 AND cluster=? AND operator=?", cluster, []byte(operator)).Scan(&epochToken, &epoch)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return nil, err
	default:
		if owner, n, verifyErr := trust.VerifyCatalogEpoch(epochToken, cluster, operator); verifyErr == nil && n == epoch && n == 1 && owner == node {
			if _, err := db.ExecContext(ctx, "INSERT OR IGNORE INTO catalog_owner_ready(owner,epoch) VALUES(?,?)", owner, n); err != nil {
				return nil, err
			}
		}
	}
	return &Catalog{db, cluster, node, append(ed25519.PublicKey(nil), operator...)}, nil
}

func valid(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// Import returns the current record on exact replay without reverting later edits.
func (c *Catalog) Import(ctx context.Context, epoch int64, in Import) (User, error) {
	if !valid(in.Source) || !valid(in.LegacyID) || !valid(in.Name) {
		return User{}, ErrInvalid
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return User{}, err
	}
	tx, err := c.write(ctx, epoch)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	var u User
	err = tx.QueryRowContext(ctx, `INSERT INTO catalog_users(id,source,legacy,imported_name,name,version)
 VALUES(?,?,?,?,?,1) ON CONFLICT(source,legacy) DO UPDATE SET id=catalog_users.id
 WHERE imported_name=excluded.imported_name
 AND NOT EXISTS(SELECT 1 FROM catalog_tombstones WHERE id=catalog_users.id)
 RETURNING id,name,version`,
		id.String(), in.Source, in.LegacyID, in.Name, in.Name).Scan(&u.ID, &u.Name, &u.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrConflict
	}
	if err != nil {
		return User{}, err
	}
	if err = recordFeed(ctx, tx, u.ID, u.Name, u.Version, false); err != nil {
		return User{}, err
	}
	if err = tx.Commit(); err != nil {
		return User{}, err
	}
	return u, nil
}

// Rename records the operation and conditional update in the same transaction.
func (c *Catalog) Rename(ctx context.Context, epoch int64, op, id string, expected int64, name string) (User, error) {
	if !valid(op) || !valid(id) || !valid(name) || expected < 1 || expected == 1<<63-1 {
		return User{}, ErrInvalid
	}
	return c.mutate(ctx, epoch, op, User{id, name, expected + 1})
}

// Create reserves an Owner-generated UUID. The empty source is reserved
// for native records and is never accepted by Import.
func (c *Catalog) Create(ctx context.Context, epoch int64, op, name string) (User, error) {
	if !valid(op) || !valid(name) {
		return User{}, ErrInvalid
	}
	return c.mutate(ctx, epoch, op, User{Name: name, Version: 1})
}

// Delete records a tombstone without releasing the import identity.
// Revocation of permissions and profile operations are separate commands.
func (c *Catalog) Delete(ctx context.Context, epoch int64, op, id string, expected int64) (User, error) {
	if !valid(op) || !valid(id) || expected < 1 || expected == 1<<63-1 {
		return User{}, ErrInvalid
	}
	return c.mutate(ctx, epoch, op, User{ID: id, Version: expected + 1})
}

// The original edit ledger stores the resulting version and name. Only
// creation yields version 1 and only deletion yields an empty name.
// A replay returns the original receipt, never the current projection.
func (c *Catalog) mutate(ctx context.Context, epoch int64, op string, u User) (User, error) {
	tx, err := c.write(ctx, epoch)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	var reserved bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM catalog_commands WHERE operation=?)", op).Scan(&reserved); err != nil {
		return User{}, err
	}
	if reserved {
		return User{}, ErrConflict
	}
	result, err := mutateTx(ctx, tx, op, u)
	if err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return result, nil
}

func mutateTx(ctx context.Context, tx *sql.Tx, op string, u User) (User, error) {
	var previous User
	err := tx.QueryRowContext(ctx, "SELECT id,name,version FROM catalog_edits WHERE operation=?", op).Scan(&previous.ID, &previous.Name, &previous.Version)
	if err == nil {
		if u.Version == 1 {
			u.ID = previous.ID
		}
		if previous != u {
			return User{}, ErrConflict
		}
		return previous, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return User{}, err
	}
	if u.Version == 1 {
		id, err := uuid.NewRandom()
		if err != nil {
			return User{}, err
		}
		u.ID = id.String()
		if _, err := tx.ExecContext(ctx, "INSERT INTO catalog_users(id,source,legacy,imported_name,name,version) VALUES(?,'',?,'',?,1)", u.ID, u.ID, u.Name); err != nil {
			return User{}, err
		}
	} else {
		var version int64
		err = tx.QueryRowContext(ctx, `UPDATE catalog_users SET name=?,version=version+1 WHERE id=? AND version=?
 AND NOT EXISTS(SELECT 1 FROM catalog_tombstones WHERE id=catalog_users.id)
 RETURNING version`, u.Name, u.ID, u.Version-1).Scan(&version)
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrConflict
		}
		if err != nil {
			return User{}, err
		}
		if u.Name == "" {
			if _, err := tx.ExecContext(ctx, "INSERT INTO catalog_tombstones(id,version) VALUES(?,?)", u.ID, version); err != nil {
				return User{}, err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO catalog_edits(operation,id,name,version) VALUES(?,?,?,?)", op, u.ID, u.Name, u.Version); err != nil {
		return User{}, err
	}
	if err := recordFeed(ctx, tx, u.ID, u.Name, u.Version, u.Name == ""); err != nil {
		return User{}, err
	}
	return u, nil
}

// recordFeed appends an immutable Owner projection entry when the visible state changes.
func recordFeed(ctx context.Context, tx *sql.Tx, id, name string, version int64, deleted bool) error {
	flag := 0
	if deleted {
		flag = 1
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM catalog_feed
 WHERE seq=(SELECT MAX(seq) FROM catalog_feed WHERE id=?)
 AND name=? AND version=? AND deleted=?)`, id, name, version, flag).Scan(&exists); err != nil {
		return err
	}
	if exists == 1 {
		return nil
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO catalog_feed(id,name,version,deleted) VALUES(?,?,?,?)", id, name, version, flag)
	return err
}

// ImportLookup describes the current record for a legacy import key without
// mutating the catalog. It is used by dry-run and conflict resolution.
type ImportLookup struct {
	User         User
	ImportedName string
	Tombstoned   bool
}

// LookupImport is a read-only lookup for E08-S09 dry-run. It requires the
// local node to be the current catalog owner.
func (c *Catalog) LookupImport(ctx context.Context, source, legacy string) (ImportLookup, bool, error) {
	if !valid(source) || !valid(legacy) {
		return ImportLookup{}, false, ErrInvalid
	}
	owner, _, err := c.Current(ctx)
	if err != nil {
		return ImportLookup{}, false, err
	}
	if owner != c.node {
		return ImportLookup{}, false, ErrEpoch
	}
	var out ImportLookup
	var id, name, imported string
	var version int64
	var tomb int
	err = c.db.QueryRowContext(ctx, `SELECT u.id,u.name,u.version,u.imported_name,
		EXISTS(SELECT 1 FROM catalog_tombstones t WHERE t.id=u.id)
		FROM catalog_users u WHERE u.source=? AND u.legacy=?`, source, legacy).Scan(&id, &name, &version, &imported, &tomb)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportLookup{}, false, nil
	}
	if err != nil {
		return ImportLookup{}, false, err
	}
	out = ImportLookup{User: User{ID: id, Name: name, Version: version}, ImportedName: imported, Tombstoned: tomb != 0}
	return out, true, nil
}
