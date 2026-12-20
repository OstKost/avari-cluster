// Package fakegate provides a durable simulated runtime for local experiments.
package fakegate

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	_ "modernc.org/sqlite"
)

var (
	ErrStaleGeneration = errors.New("invalid or stale runtime generation")
	ErrMutationIDReuse = profiles.ErrOperationIDReuse
)

type Gate struct{ db *sql.DB }

func Open(path string) (*Gate, error) {
	if path == "" {
		return nil, errors.New("database path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := &url.URL{Scheme: "file", Path: absolute}
	q := uri.Query()
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(FULL)")
	uri.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode = WAL").Scan(&mode); err != nil || mode != "wal" {
		db.Close()
		return nil, fmt.Errorf("enable WAL: mode=%q error=%v", mode, err)
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS synthetic_credentials(profile_id TEXT PRIMARY KEY NOT NULL,token BLOB NOT NULL CHECK(length(token)=32));
 CREATE TABLE IF NOT EXISTS actual (profile_id TEXT PRIMARY KEY NOT NULL, profile_json TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS mutations (operation_id TEXT PRIMARY KEY NOT NULL, profile_json TEXT NOT NULL)`)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize fake Gate: %w", err)
	}
	return &Gate{db: db}, nil
}

func (g *Gate) Close() error { return g.db.Close() }

// Ensure commits the mutation, simulated state and disposable lab token
// together. The token never leaves FakeGate and cannot grant network access.
func (g *Gate) Ensure(ctx context.Context, operationID string, desired profiles.Profile) error {
	if !desired.ValidRotation() || operationID == "" || desired.ID == "" || desired.OwnerID == "" || desired.Protocol == "" || desired.Version == 0 {
		return ErrStaleGeneration
	}
	conn, err := g.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin mutation: %w", err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var encoded string
	err = conn.QueryRowContext(ctx, "SELECT profile_json FROM mutations WHERE operation_id = ?", operationID).Scan(&encoded)
	if err == nil {
		var existing profiles.Profile
		if err := json.Unmarshal([]byte(encoded), &existing); err != nil {
			return err
		}
		if existing != desired {
			return ErrMutationIDReuse
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	err = conn.QueryRowContext(ctx, "SELECT profile_json FROM actual WHERE profile_id = ?", desired.ID).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		if desired.Version != 1 || desired.Revoked || desired.Blocked {
			return ErrStaleGeneration
		}
	} else if err != nil {
		return err
	} else {
		var existing profiles.Profile
		if err := json.Unmarshal([]byte(encoded), &existing); err != nil {
			return err
		}
		if !desired.RotationFollows(existing) || (desired.RotatedAt == desired.Version && existing.Blocked) {
			return ErrStaleGeneration
		}
		if existing.Version == ^uint64(0) || desired.Version != existing.Version+1 || existing.OwnerID != desired.OwnerID || existing.Protocol != desired.Protocol || existing.Revoked {
			return ErrStaleGeneration
		}
	}
	switch {
	case desired.Revoked:
		_, err = conn.ExecContext(ctx, "DELETE FROM synthetic_credentials WHERE profile_id=?", desired.ID)
	case desired.Version == 1 || desired.RotatedAt == desired.Version:
		var token [32]byte
		if _, e := rand.Read(token[:]); e != nil {
			return e
		}
		_, err = conn.ExecContext(ctx, "INSERT OR REPLACE INTO synthetic_credentials(profile_id,token) VALUES(?,?)", desired.ID, token[:])
	}
	if err != nil {
		return err
	}
	profileJSON, err := json.Marshal(desired)
	if err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO actual (profile_id, profile_json) VALUES (?, ?)
		ON CONFLICT(profile_id) DO UPDATE SET profile_json = excluded.profile_json`, desired.ID, string(profileJSON)); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO mutations (operation_id, profile_json) VALUES (?, ?)", operationID, string(profileJSON)); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit fake mutation: %w", err)
	}
	return nil
}

func (g *Gate) Observe(ctx context.Context, profileID string) (*profiles.Profile, error) {
	var encoded string
	err := g.db.QueryRowContext(ctx, "SELECT profile_json FROM actual WHERE profile_id = ?", profileID).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var profile profiles.Profile
	if err := json.Unmarshal([]byte(encoded), &profile); err != nil {
		return nil, err
	}
	return &profile, nil
}

// Export reads the token and the active runtime state in one SQLite snapshot.
// The lab format is intentionally unusable as a VPN configuration.
func (g *Gate) Export(ctx context.Context, expected profiles.Profile) ([]byte, error) {
	if expected.Blocked || expected.Revoked {
		return nil, ErrStaleGeneration
	}
	var encoded string
	var token []byte
	err := g.db.QueryRowContext(ctx, "SELECT profile_json,token FROM actual JOIN synthetic_credentials USING(profile_id) WHERE profile_id=?", expected.ID).Scan(&encoded, &token)
	var actual profiles.Profile
	if err != nil || json.Unmarshal([]byte(encoded), &actual) != nil || actual != expected || len(token) != 32 {
		return nil, ErrStaleGeneration
	}
	return json.Marshal(struct {
		Format string
		Token  []byte
	}{"avari-lab-v1", token})
}

func (*Gate) Protocols() []string { return []string{"awg"} }
