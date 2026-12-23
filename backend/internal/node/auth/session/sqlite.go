package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore persists sessions in a Node-local SQLite database. It is
// separate from the command storage schema so it can live in the Node's
// existing database after an explicit migration or in its own auth database.
type SQLiteStore struct{ db *sql.DB }

// OpenSQLite opens (or creates) an auth database and ensures the session table.
func OpenSQLite(path string) (*SQLiteStore, error) {
	if path == "" {
		return nil, errors.New("database path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := &url.URL{Scheme: "file", Path: absolute}
	query := uri.Query()
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "synchronous(FULL)")
	uri.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	store, err := NewSQLiteStore(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

// NewSQLiteStore wraps an existing database handle and ensures the schema.
func NewSQLiteStore(db *sql.DB) (*SQLiteStore, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS auth_sessions (
		token_hash BLOB PRIMARY KEY NOT NULL,
		actor_id TEXT NOT NULL,
		role TEXT NOT NULL,
		cluster_id TEXT NOT NULL,
		node_id TEXT NOT NULL,
		csrf_hash BLOB NOT NULL,
		created_at INTEGER NOT NULL,
		last_seen INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS auth_sessions_actor ON auth_sessions(actor_id);
	UPDATE auth_sessions SET role='admin' WHERE role IN ('web-admin','desktop-admin');`); err != nil {
		return nil, fmt.Errorf("initialize auth schema: %w", err)
	}
	return &SQLiteStore{db: db}, nil
}

func (s *SQLiteStore) Put(ctx context.Context, session Session) error {
	if session.ClusterID == "" || session.NodeID == "" || session.ActorID == "" || session.Role == "" || session.CreatedAt.IsZero() || session.LastSeen.IsZero() {
		return ErrInvalid
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO auth_sessions
		(token_hash, actor_id, role, cluster_id, node_id, csrf_hash, created_at, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(token_hash) DO NOTHING`,
		session.TokenHash[:], session.ActorID, session.Role, session.ClusterID, session.NodeID, session.CSRFHash[:], session.CreatedAt.UnixNano(), session.LastSeen.UnixNano())
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return ErrInvalid
	}
	return nil
}

func (s *SQLiteStore) Get(ctx context.Context, hash [32]byte) (Session, error) {
	var session Session
	var tokenHash, csrfHash []byte
	var createdAt, lastSeen int64
	err := s.db.QueryRowContext(ctx, `SELECT token_hash, actor_id, role, cluster_id, node_id, csrf_hash, created_at, last_seen
		FROM auth_sessions WHERE token_hash = ?`, hash[:]).Scan(&tokenHash, &session.ActorID, &session.Role, &session.ClusterID, &session.NodeID, &csrfHash, &createdAt, &lastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	if len(tokenHash) != 32 || len(csrfHash) != 32 {
		return Session{}, ErrInvalid
	}
	copy(session.TokenHash[:], tokenHash)
	copy(session.CSRFHash[:], csrfHash)
	session.CreatedAt = time.Unix(0, createdAt).UTC()
	session.LastSeen = time.Unix(0, lastSeen).UTC()
	return session, nil
}

func (s *SQLiteStore) Update(ctx context.Context, session Session) error {
	result, err := s.db.ExecContext(ctx, `UPDATE auth_sessions SET last_seen = ? WHERE token_hash = ?`, session.LastSeen.UnixNano(), session.TokenHash[:])
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLiteStore) Delete(ctx context.Context, hash [32]byte) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE token_hash = ?`, hash[:])
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLiteStore) DeleteActor(ctx context.Context, actorID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE actor_id = ?`, actorID)
	return err
}
