package importusers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Binding struct {
	Source        string
	LegacyID      string
	ActorID       string
	CatalogUserID string
	ProfileID     string
	UpdatedAt     time.Time
}

type Store struct{ db *sql.DB }

func OpenStore(path string) (*Store, error) {
	if path == "" {
		return nil, ErrInvalid
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := &url.URL{Scheme: "file", Path: abs}
	q := uri.Query()
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(FULL)")
	uri.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS import_bindings(
		source TEXT NOT NULL,
		legacy_id TEXT NOT NULL,
		actor_id TEXT NOT NULL,
		catalog_user_id TEXT NOT NULL,
		profile_id TEXT NOT NULL DEFAULT '',
		updated_at INTEGER NOT NULL,
		PRIMARY KEY(source,legacy_id)
	);
	CREATE TABLE IF NOT EXISTS import_batches(
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		at INTEGER NOT NULL,
		report_json TEXT NOT NULL
	);`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize import store: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) GetBinding(ctx context.Context, source, legacy string) (Binding, bool, error) {
	if source == "" || legacy == "" {
		return Binding{}, false, ErrInvalid
	}
	var b Binding
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT source,legacy_id,actor_id,catalog_user_id,profile_id,updated_at
		FROM import_bindings WHERE source=? AND legacy_id=?`, source, legacy).Scan(&b.Source, &b.LegacyID, &b.ActorID, &b.CatalogUserID, &b.ProfileID, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return Binding{}, false, nil
	}
	if err != nil {
		return Binding{}, false, err
	}
	b.UpdatedAt = time.Unix(0, at).UTC()
	return b, true, nil
}

func (s *Store) SaveBinding(ctx context.Context, b Binding) error {
	if b.Source == "" || b.LegacyID == "" || b.ActorID == "" || b.CatalogUserID == "" {
		return ErrInvalid
	}
	at := b.UpdatedAt
	if at.IsZero() {
		at = time.Now()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO import_bindings(source,legacy_id,actor_id,catalog_user_id,profile_id,updated_at)
		VALUES(?,?,?,?,?,?) ON CONFLICT(source,legacy_id) DO UPDATE SET
		actor_id=excluded.actor_id,catalog_user_id=excluded.catalog_user_id,
		profile_id=CASE WHEN excluded.profile_id<>'' THEN excluded.profile_id ELSE import_bindings.profile_id END,
		updated_at=excluded.updated_at`,
		b.Source, b.LegacyID, b.ActorID, b.CatalogUserID, b.ProfileID, at.UnixNano())
	return err
}

func (s *Store) SaveBatch(ctx context.Context, r Report) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO import_batches(at,report_json) VALUES(?,?)`, time.Now().UnixNano(), string(raw))
	return err
}

func (s *Store) BatchCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM import_batches").Scan(&n)
	return n, err
}

func (s *Store) LastBatch(ctx context.Context) (string, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT report_json FROM import_batches ORDER BY id DESC LIMIT 1").Scan(&raw)
	return raw, err
}
