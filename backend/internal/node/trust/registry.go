package trust

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	jose "github.com/go-jose/go-jose/v4"
	_ "modernc.org/sqlite"
)

var (
	ErrMissingGrantEvent  = errors.New("grant event predecessor missing")
	ErrGrantEventConflict = errors.New("grant event conflicts with recorded history")
)

// SignedRegistry stores a single cluster's authority-signed grant history.
// Event format and bootstrap policy are experimental pending the Security ADR.
type SignedRegistry struct {
	db      *sql.DB
	cluster string
	root    ed25519.PublicKey
}

func OpenRegistry(path, cluster string, root ed25519.PublicKey) (*SignedRegistry, error) {
	return openRegistry(path, cluster, root, nodeRegistry)
}

type registryMode uint8

const (
	nodeRegistry registryMode = iota
	createIssuer
	existingIssuer
)

// InitMembershipIssuer exclusively creates the offline membership journal.
func InitMembershipIssuer(path, cluster string, root ed25519.PublicKey) error {
	r, err := openRegistry(path, cluster, root, createIssuer)
	if err != nil {
		return err
	}
	return r.Close()
}

// OpenMembershipIssuer never initializes an absent or unmarked journal.
func OpenMembershipIssuer(path, cluster string, root ed25519.PublicKey) (*SignedRegistry, error) {
	return openRegistry(path, cluster, root, existingIssuer)
}

func openRegistry(path, cluster string, root ed25519.PublicKey, role registryMode) (*SignedRegistry, error) {
	if path == "" || cluster == "" || len(root) != ed25519.PublicKeySize {
		return nil, ErrUnauthorized
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := &url.URL{Scheme: "file", Path: absolute}
	q := uri.Query()
	if role == createIssuer {
		f, err := os.OpenFile(absolute, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	}
	if role != nodeRegistry {
		q.Set("mode", "rw")
	}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(FULL)")
	uri.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	fail := func(err error) (*SignedRegistry, error) { db.Close(); return nil, err }
	if role == existingIssuer {
		var marker int
		if err := db.QueryRow("SELECT initialized FROM membership_issuer").Scan(&marker); err != nil {
			return fail(fmt.Errorf("open initialized membership issuer: %w", err))
		}
		if marker != 1 {
			return fail(errors.New("invalid membership issuer"))
		}
	}
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return fail(err)
	}
	if mode != "wal" {
		return fail(fmt.Errorf("WAL unavailable: %s", mode))
	}
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fail(err)
	}
	initErr := func() error {
		defer conn.Close()
		if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			return err
		}
		defer conn.ExecContext(ctx, "ROLLBACK")
		var version int
		if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if role == nodeRegistry {
			var issuer bool
			if err := conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='membership_issuer')").Scan(&issuer); err != nil {
				return err
			}
			if issuer {
				return errors.New("membership issuer cannot be used as node registry")
			}
		}
		if version == 0 && role == existingIssuer {
			return errors.New("uninitialized membership issuer")
		}
		if role == createIssuer {
			if version != 0 {
				return errors.New("issuer already initialized")
			}
			if _, err := conn.ExecContext(ctx, "CREATE TABLE membership_issuer(initialized INTEGER PRIMARY KEY CHECK(initialized=1)); INSERT INTO membership_issuer VALUES (1)"); err != nil {
				return err
			}
		}
		if version > 4 {
			return fmt.Errorf("unsupported trust database version %d", version)
		}
		if version == 0 {
			_, err := conn.ExecContext(ctx, `CREATE TABLE identity (cluster_id TEXT NOT NULL, root BLOB NOT NULL);
				CREATE TABLE grants (grant_id TEXT PRIMARY KEY NOT NULL, grant_jws TEXT NOT NULL, revoked INTEGER NOT NULL);
				CREATE TABLE grant_events (grant_id TEXT NOT NULL, version INTEGER NOT NULL, event_jws TEXT NOT NULL, PRIMARY KEY (grant_id,version));
				PRAGMA user_version = 1`)
			if err != nil {
				return err
			}
			if _, err := conn.ExecContext(ctx, "INSERT INTO identity (cluster_id, root) VALUES (?, ?)", cluster, []byte(root)); err != nil {
				return err
			}
			version = 1
		}
		if version == 1 {
			_, err := conn.ExecContext(ctx, `CREATE TABLE nodes (
				node_id TEXT PRIMARY KEY NOT NULL, tls_spki BLOB UNIQUE NOT NULL,
				signing_key BLOB UNIQUE NOT NULL, revoked INTEGER NOT NULL
			);
			CREATE TABLE node_events (
				node_id TEXT NOT NULL, version INTEGER NOT NULL, event_jws TEXT NOT NULL,
				PRIMARY KEY(node_id, version)
			);
			PRAGMA user_version = 2`)
			if err != nil {
				return err
			}
			version = 2
		}
		if version == 2 {
			_, err := conn.ExecContext(ctx, `CREATE TABLE trust_events (
				sequence INTEGER PRIMARY KEY AUTOINCREMENT, event_jws TEXT NOT NULL UNIQUE
			);
			INSERT INTO trust_events (event_jws) SELECT event_jws FROM grant_events ORDER BY rowid;
			INSERT INTO trust_events (event_jws) SELECT event_jws FROM node_events ORDER BY rowid;
			PRAGMA user_version = 3`)
			if err != nil {
				return err
			}
		}
		var storedCluster string
		var storedRoot []byte
		if err := conn.QueryRowContext(ctx, "SELECT cluster_id,root FROM identity").Scan(&storedCluster, &storedRoot); err != nil {
			return err
		}
		if storedCluster != cluster || !bytes.Equal(storedRoot, root) {
			return errors.New("trust database identity mismatch")
		}
		if version < 4 {
			if err := migrateNodeKeys(ctx, conn, root); err != nil {
				return err
			}
		}
		_, err := conn.ExecContext(ctx, "COMMIT")
		return err
	}()
	if initErr != nil {
		return fail(fmt.Errorf("initialize trust database: %w", initErr))
	}
	return &SignedRegistry{db: db, cluster: cluster, root: append(ed25519.PublicKey(nil), root...)}, nil
}

func (r *SignedRegistry) Close() error { return r.db.Close() }

// ApplySigned validates the authority signature before applying a versioned
// issue or revoke event. An accepted revoke cannot be undone by an old issue.
func (r *SignedRegistry) ApplySigned(ctx context.Context, event string) error {
	if len(event) == 0 || len(event) > 65536 {
		return ErrUnauthorized
	}
	parsed, err := jose.ParseSignedCompact(event, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(parsed.Signatures) != 1 {
		return ErrUnauthorized
	}
	if parsed.Signatures[0].Protected.ExtraHeaders[jose.HeaderType] == "avari-node-event-v1" {
		return r.ApplyMembership(ctx, event)
	}
	payload, err := verifyJWS(event, "avari-grant-event-v1", r.root)
	if err != nil {
		return ErrUnauthorized
	}
	fields, ok := array(payload, 6)
	if !ok {
		return ErrUnauthorized
	}
	var typ, cluster, grantID, action, grant string
	var version uint64
	if !decode(fields[0], &typ) || !decode(fields[1], &cluster) || !decode(fields[2], &grantID) || !decode(fields[3], &version) || !decode(fields[4], &action) || !decode(fields[5], &grant) {
		return ErrUnauthorized
	}
	if typ != "avari-grant-event-v1" || cluster != r.cluster || grantID == "" || !((action == "issue" && version == 1) || (action == "revoke" && version == 2)) {
		return ErrUnauthorized
	}
	grantPayload, err := verifyJWS(grant, "avari-grant-v1", r.root)
	if err != nil {
		return ErrUnauthorized
	}
	grantFields, ok := array(grantPayload, 9)
	if !ok {
		return ErrUnauthorized
	}
	var grantType, grantCluster, grantName, owner, profile, kind string
	var subject []byte
	var nbf, exp int64
	if !decode(grantFields[0], &grantType) || !decode(grantFields[1], &grantCluster) || !decode(grantFields[2], &grantName) || !decode(grantFields[3], &subject) || !decode(grantFields[4], &owner) || !decode(grantFields[5], &profile) || !decode(grantFields[6], &kind) || !decode(grantFields[7], &nbf) || !decode(grantFields[8], &exp) {
		return ErrUnauthorized
	}
	if grantType != "avari-grant-v1" || grantCluster != cluster || grantName != grantID || len(subject) != ed25519.PublicKeySize || owner == "" || profile == "" || (kind != "create" && kind != "revoke") || nbf <= 0 || exp <= nbf {
		return ErrUnauthorized
	}
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var saved string
	err = conn.QueryRowContext(ctx, "SELECT event_jws FROM grant_events WHERE grant_id = ? AND version = ?", grantID, version).Scan(&saved)
	if err == nil {
		if saved != event {
			return ErrGrantEventConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if version == 1 {
		_, err = conn.ExecContext(ctx, "INSERT INTO grants (grant_id, grant_jws, revoked) VALUES (?, ?, 0)", grantID, grant)
		if err != nil {
			return fmt.Errorf("record grant: %w", err)
		}
	} else {
		var previous string
		var revoked bool
		err = conn.QueryRowContext(ctx, "SELECT grant_jws, revoked FROM grants WHERE grant_id = ?", grantID).Scan(&previous, &revoked)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrMissingGrantEvent
		}
		if err != nil {
			return err
		}
		if previous != grant || revoked {
			return ErrGrantEventConflict
		}
		if _, err := conn.ExecContext(ctx, "UPDATE grants SET revoked = 1 WHERE grant_id = ?", grantID); err != nil {
			return err
		}
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO grant_events (grant_id, version, event_jws) VALUES (?, ?, ?)", grantID, version, event); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO trust_events (event_jws) VALUES (?)", event); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	return nil
}

func (r *SignedRegistry) GrantActive(ctx context.Context, cluster, grantID, signedGrant string) (bool, error) {
	if cluster != r.cluster || grantID == "" || signedGrant == "" {
		return false, nil
	}
	var grant string
	var revoked bool
	err := r.db.QueryRowContext(ctx, "SELECT grant_jws, revoked FROM grants WHERE grant_id = ?", grantID).Scan(&grant, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !revoked && grant == signedGrant, nil
}
