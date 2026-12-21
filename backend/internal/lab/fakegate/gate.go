// Package fakegate provides a durable simulated runtime for local experiments.
package fakegate

import (
	"context"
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
	ErrMutationIDReuse = errors.New("mutation ID used for another profile state")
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
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS actual (profile_id TEXT PRIMARY KEY NOT NULL, profile_json TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS mutations (operation_id TEXT PRIMARY KEY NOT NULL, profile_json TEXT NOT NULL)`)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize fake Gate: %w", err)
	}
	return &Gate{db: db}, nil
}

func (g *Gate) Close() error { return g.db.Close() }

// Ensure atomically records simulated state and mutation ID. No VPN resources
// or credentials are created by this implementation.
func (g *Gate) Ensure(ctx context.Context, operationID string, desired profiles.Profile) error {
	if operationID == "" || desired.ID == "" || desired.OwnerID == "" || desired.Protocol == "" || desired.Version == 0 {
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
		if desired.Version != 1 || desired.Revoked {
			return ErrStaleGeneration
		}
	} else if err != nil {
		return err
	} else {
		var existing profiles.Profile
		if err := json.Unmarshal([]byte(encoded), &existing); err != nil {
			return err
		}
		if existing.Version == ^uint64(0) || desired.Version != existing.Version+1 || existing.OwnerID != desired.OwnerID || existing.Protocol != desired.Protocol || existing.Revoked {
			return ErrStaleGeneration
		}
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

// ProfileCount includes revoked records and excludes mutation history.
func (g *Gate) ProfileCount(ctx context.Context) (int64, error) {

	var n int64
	err := g.db.QueryRowContext(ctx, "SELECT count(*) FROM actual").Scan(&n)
	return n, err
}
