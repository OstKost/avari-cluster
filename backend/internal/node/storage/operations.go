// Package storage persists local node state. It does not authorize commands.
package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"github.com/OstKost/avari-cluster/backend/internal/node/opstore"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	_ "modernc.org/sqlite"
)

var (
	ErrOperationIDReuse = profiles.ErrOperationIDReuse
	ErrNotFound         = profiles.ErrNotFound
)

type Status string

// AcceptedLocally confirms persistence on this node only.
const (
	AcceptedLocally Status = Status(opstore.AcceptedLocally)
	Applying        Status = Status(opstore.Applying)
	Applied         Status = Status(opstore.Applied)
	Conflict        Status = Status(opstore.Conflict)
)

type Operation struct {
	Command profiles.Command
	Status  Status
}

func (s *Store) OperationStatus(ctx context.Context, operationID string) (string, error) {
	op, err := s.Get(ctx, operationID)
	if err != nil {
		return "", err
	}
	return string(op.Status), nil
}

type Store struct{ db *sql.DB }

// Open opens a node-local SQLite database and applies the initial schema.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("database path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("database path: %w", err)
	}
	uri := &url.URL{Scheme: "file", Path: absolute}
	query := uri.Query()
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "synchronous(FULL)")
	query.Add("_pragma", "foreign_keys(ON)")
	uri.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	fail := func(err error) (*Store, error) { db.Close(); return nil, err }
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return fail(fmt.Errorf("enable WAL: %w", err))
	}
	if mode != "wal" {
		return fail(fmt.Errorf("WAL unavailable: %s", mode))
	}
	tx, err := db.Begin()
	if err != nil {
		return fail(err)
	}
	defer tx.Rollback()
	failTransaction := func(err error) (*Store, error) {
		tx.Rollback()
		return fail(err)
	}
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return failTransaction(err)
	}
	if version > 10 {
		return failTransaction(fmt.Errorf("unsupported database version %d", version))
	}
	if version == 0 {
		_, err = tx.Exec(`CREATE TABLE operations (
			operation_id TEXT PRIMARY KEY NOT NULL,
			command_json TEXT NOT NULL,
			status TEXT NOT NULL
		); PRAGMA user_version = 1`)
		if err != nil {
			return failTransaction(fmt.Errorf("initialize schema: %w", err))
		}
		version = 1
	}
	if version == 1 {
		_, err = tx.Exec(`CREATE TABLE operations_v2 (
			operation_id TEXT PRIMARY KEY NOT NULL,
			command_json TEXT NOT NULL,
			status TEXT NOT NULL
		);
		INSERT INTO operations_v2 SELECT operation_id, command_json, status FROM operations;
		DROP TABLE operations;
		ALTER TABLE operations_v2 RENAME TO operations;
		CREATE TABLE profiles (
			profile_id TEXT PRIMARY KEY NOT NULL,
			profile_json TEXT NOT NULL
		);
		CREATE TABLE decisions (
			operation_id TEXT PRIMARY KEY NOT NULL REFERENCES operations(operation_id),
			decision_json TEXT NOT NULL
		);
		CREATE TABLE runtime_jobs (
			operation_id TEXT PRIMARY KEY NOT NULL REFERENCES decisions(operation_id),
			profile_json TEXT NOT NULL,
			status TEXT NOT NULL
		);
		PRAGMA user_version = 2`)
		if err != nil {
			return failTransaction(fmt.Errorf("migrate schema to version 2: %w", err))
		}
		version = 2
	}
	if version == 2 {
		_, err = tx.Exec(`CREATE TABLE remote_observations (
			operation_id TEXT PRIMARY KEY NOT NULL REFERENCES decisions(operation_id),
			owner_id TEXT NOT NULL,
			profile_json TEXT NOT NULL
		); PRAGMA user_version = 3`)
		if err != nil {
			return failTransaction(fmt.Errorf("migrate schema to version 3: %w", err))
		}
		version = 3
	}
	if version == 3 {
		_, err = tx.Exec(`CREATE TABLE signed_commands (
			operation_id TEXT PRIMARY KEY NOT NULL REFERENCES operations(operation_id),
			envelope BLOB NOT NULL
		); PRAGMA user_version = 4`)
		if err != nil {
			return failTransaction(fmt.Errorf("migrate schema to version 4: %w", err))
		}
	}
	if version < 5 {
		if _, err := tx.Exec(auditSchema); err != nil {
			return failTransaction(fmt.Errorf("migrate audit schema: %w", err))
		}
	}
	if version < 6 {
		if err := validateAppliedProfiles(tx); err != nil {
			return failTransaction(fmt.Errorf("validate runtime confirmations: %w", err))
		}
		if _, err := tx.Exec(snapshotSchema); err != nil {
			return failTransaction(fmt.Errorf("migrate confirmation schema: %w", err))
		}
	}
	if version < 7 {
		if _, err := tx.Exec(auditRotationSchema); err != nil {
			return failTransaction(fmt.Errorf("migrate rotation audit: %w", err))
		}
	}
	if version < 8 {
		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS profile_metadata (
			profile_id TEXT PRIMARY KEY NOT NULL REFERENCES profiles(profile_id) ON DELETE CASCADE,
			name TEXT NOT NULL DEFAULT '',
			route TEXT NOT NULL DEFAULT '',
			user_id TEXT NOT NULL DEFAULT '',
			server_id TEXT NOT NULL DEFAULT ''
		);
		INSERT OR IGNORE INTO profile_metadata(profile_id, name, route, user_id, server_id)
		SELECT p.profile_id,
			COALESCE((SELECT json_extract(o.command_json,'$.Name') FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id AND COALESCE(json_extract(o.command_json,'$.Name'),'')!='' ORDER BY o.rowid DESC LIMIT 1),''),
			COALESCE((SELECT json_extract(o.command_json,'$.Route') FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id AND COALESCE(json_extract(o.command_json,'$.Route'),'')!='' ORDER BY o.rowid DESC LIMIT 1),''),
			COALESCE((SELECT json_extract(o.command_json,'$.UserID') FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id AND COALESCE(json_extract(o.command_json,'$.UserID'),'')!='' ORDER BY o.rowid DESC LIMIT 1),''),
			COALESCE((SELECT json_extract(o.command_json,'$.ServerID') FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id AND COALESCE(json_extract(o.command_json,'$.ServerID'),'')!='' ORDER BY o.rowid DESC LIMIT 1),'')
		FROM profiles p;
		PRAGMA user_version = 8`); err != nil {
			return failTransaction(fmt.Errorf("migrate profile metadata: %w", err))
		}
		version = 8
	}
	if version < 9 {
		if _, err := tx.Exec(auditAccessSchema); err != nil {
			return failTransaction(fmt.Errorf("migrate access audit: %w", err))
		}
		version = 9
	}
	if version < 10 {
		if _, err := tx.Exec(billingSchema); err != nil {
			return failTransaction(fmt.Errorf("migrate billing ledger: %w", err))
		}
		version = 10
	}
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS discovery_head(
 cluster TEXT PRIMARY KEY NOT NULL,
 version BLOB NOT NULL CHECK(typeof(version)='blob' AND length(version)=8),
 digest BLOB NOT NULL CHECK(typeof(digest)='blob' AND length(digest)=32))`); err != nil {
		return failTransaction(fmt.Errorf("initialize discovery: %w", err))
	}
	if err := tx.Commit(); err != nil {
		return fail(fmt.Errorf("commit schema: %w", err))
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Accept persists a previously authorized command. A repeated identical
// command returns created=false. Local acceptance makes no claim about Owner
// execution or replication. Callers must authorize every request, including retries.
func (s *Store) Accept(ctx context.Context, cmd profiles.Command) (bool, error) {
	return s.accept(ctx, cmd, nil, "")
}

func (s *Store) Get(ctx context.Context, operationID string) (Operation, error) {
	var encoded string
	var operation Operation
	err := s.db.QueryRowContext(ctx, "SELECT command_json, status FROM operations WHERE operation_id = ?", operationID).Scan(&encoded, &operation.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return Operation{}, ErrNotFound
	}
	if err != nil {
		return Operation{}, fmt.Errorf("read operation: %w", err)
	}
	if err := json.Unmarshal([]byte(encoded), &operation.Command); err != nil {
		return Operation{}, fmt.Errorf("decode operation: %w", err)
	}
	return operation, nil
}
