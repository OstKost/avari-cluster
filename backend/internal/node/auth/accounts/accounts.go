// Package accounts stores Web Admin/Web ЛК/TMA accounts, passkey credentials,
// one-time TMA replay markers and authentication audit events in Node-local
// SQLite. It never stores raw passwords, session tokens or initData.
package accounts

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

var (
	ErrNotFound = errors.New("account not found")
	ErrConflict = errors.New("account conflict")
	ErrInvalid  = errors.New("invalid account input")
	ErrReplay   = errors.New("tma init data replay")
)

type Account struct {
	ActorID        string
	Login          string
	PasswordHash   string
	Role           string
	TelegramUserID int64
}

type Passkey struct {
	CredentialID []byte
	ActorID      string
	PublicKey    []byte
	Alg          int
	SignCount    uint32
	RPID         string
	Backup       bool
}

type AuditEvent struct {
	ActorID string
	Action  string
	Outcome string
	Detail  string
}

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	if path == "" {
		return nil, ErrInvalid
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
	s := &Store{db: db}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS auth_accounts (
		actor_id TEXT PRIMARY KEY NOT NULL,
		login TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL DEFAULT '',
		role TEXT NOT NULL CHECK(role IN ('web-admin','desktop-admin','user')),
		telegram_user_id INTEGER UNIQUE,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS auth_passkeys (
		credential_id BLOB PRIMARY KEY NOT NULL,
		actor_id TEXT NOT NULL REFERENCES auth_accounts(actor_id) ON DELETE CASCADE,
		public_key BLOB NOT NULL,
		alg INTEGER NOT NULL,
		sign_count INTEGER NOT NULL DEFAULT 0,
		rp_id TEXT NOT NULL,
		backup INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS auth_passkeys_actor ON auth_passkeys(actor_id);
	CREATE TABLE IF NOT EXISTS auth_audit (
		sequence INTEGER PRIMARY KEY AUTOINCREMENT,
		at INTEGER NOT NULL,
		actor_id TEXT NOT NULL,
		action TEXT NOT NULL,
		outcome TEXT NOT NULL,
		detail TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE IF NOT EXISTS auth_tma_replays (
		replay_key TEXT PRIMARY KEY NOT NULL,
		expires_at INTEGER NOT NULL
	);`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize auth schema: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func validAccount(a Account) bool {
	return a.ActorID != "" && len(a.ActorID) <= 128 && a.Login != "" && len(a.Login) <= 128 &&
		(a.Role == "web-admin" || a.Role == "desktop-admin" || a.Role == "user")
}

func (s *Store) Create(ctx context.Context, a Account) error {
	if !validAccount(a) || a.TelegramUserID < 0 {
		return ErrInvalid
	}
	now := time.Now().Unix()
	var tg any
	if a.TelegramUserID > 0 {
		tg = a.TelegramUserID
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO auth_accounts(actor_id,login,password_hash,role,telegram_user_id,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?)`, a.ActorID, a.Login, a.PasswordHash, a.Role, tg, now, now)
	if err != nil {
		if isUnique(err) {
			return ErrConflict
		}
		return err
	}
	return nil
}

func (s *Store) SetPasswordHash(ctx context.Context, actorID, hash string) error {
	if actorID == "" || hash == "" {
		return ErrInvalid
	}
	res, err := s.db.ExecContext(ctx, `UPDATE auth_accounts SET password_hash=?,updated_at=? WHERE actor_id=?`, hash, time.Now().Unix(), actorID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) FindByLogin(ctx context.Context, login string) (Account, error) {
	if login == "" {
		return Account{}, ErrNotFound
	}
	return scanAccount(s.db.QueryRowContext(ctx, `SELECT actor_id,login,password_hash,role,COALESCE(telegram_user_id,0)
		FROM auth_accounts WHERE login=?`, login))
}

func (s *Store) FindByActor(ctx context.Context, actorID string) (Account, error) {
	if actorID == "" {
		return Account{}, ErrNotFound
	}
	return scanAccount(s.db.QueryRowContext(ctx, `SELECT actor_id,login,password_hash,role,COALESCE(telegram_user_id,0)
		FROM auth_accounts WHERE actor_id=?`, actorID))
}

func (s *Store) FindByTelegramID(ctx context.Context, id int64) (Account, error) {
	if id <= 0 {
		return Account{}, ErrNotFound
	}
	return scanAccount(s.db.QueryRowContext(ctx, `SELECT actor_id,login,password_hash,role,COALESCE(telegram_user_id,0)
		FROM auth_accounts WHERE telegram_user_id=?`, id))
}

func (s *Store) BindTelegram(ctx context.Context, actorID string, telegramID int64) error {
	if actorID == "" || telegramID <= 0 {
		return ErrInvalid
	}
	res, err := s.db.ExecContext(ctx, `UPDATE auth_accounts SET telegram_user_id=?,updated_at=? WHERE actor_id=?`, telegramID, time.Now().Unix(), actorID)
	if err != nil {
		if isUnique(err) {
			return ErrConflict
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func scanAccount(row *sql.Row) (Account, error) {
	var a Account
	err := row.Scan(&a.ActorID, &a.Login, &a.PasswordHash, &a.Role, &a.TelegramUserID)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, err
	}
	return a, nil
}

func (s *Store) PutPasskey(ctx context.Context, p Passkey) error {
	if p.ActorID == "" || len(p.CredentialID) < 16 || len(p.CredentialID) > 1024 || len(p.PublicKey) == 0 || len(p.PublicKey) > 256 || p.Alg == 0 || p.RPID == "" {
		return ErrInvalid
	}
	backup := 0
	if p.Backup {
		backup = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO auth_passkeys(credential_id,actor_id,public_key,alg,sign_count,rp_id,backup,created_at)
		VALUES(?,?,?,?,?,?,?,?)`, p.CredentialID, p.ActorID, p.PublicKey, p.Alg, p.SignCount, p.RPID, backup, time.Now().Unix())
	if err != nil {
		if isUnique(err) {
			return ErrConflict
		}
		return err
	}
	return nil
}

func (s *Store) GetPasskey(ctx context.Context, credentialID []byte) (Passkey, error) {
	var p Passkey
	var backup int
	err := s.db.QueryRowContext(ctx, `SELECT credential_id,actor_id,public_key,alg,sign_count,rp_id,backup
		FROM auth_passkeys WHERE credential_id=?`, credentialID).Scan(&p.CredentialID, &p.ActorID, &p.PublicKey, &p.Alg, &p.SignCount, &p.RPID, &backup)
	if errors.Is(err, sql.ErrNoRows) {
		return Passkey{}, ErrNotFound
	}
	if err != nil {
		return Passkey{}, err
	}
	p.Backup = backup != 0
	return p, nil
}

func (s *Store) UpdatePasskeyCounter(ctx context.Context, credentialID []byte, count uint32) error {
	if len(credentialID) == 0 {
		return ErrInvalid
	}
	_, err := s.db.ExecContext(ctx, `UPDATE auth_passkeys SET sign_count=? WHERE credential_id=?`, count, credentialID)
	return err
}

// UseTMAReplay records a one-time initData marker. It returns ErrReplay when
// the marker is already present and unexpired.
func (s *Store) UseTMAReplay(ctx context.Context, key string, expires time.Time) error {
	return s.UseTMAReplayNow(ctx, key, expires, time.Now())
}

// UseTMAReplayNow is UseTMAReplay with an injectable clock for isolated tests.
func (s *Store) UseTMAReplayNow(ctx context.Context, key string, expires, nowTime time.Time) error {
	if key == "" || expires.IsZero() {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := nowTime.Unix()
	if _, err := tx.ExecContext(ctx, "DELETE FROM auth_tma_replays WHERE expires_at <= ?", now); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO auth_tma_replays(replay_key,expires_at) VALUES(?,?) ON CONFLICT(replay_key) DO NOTHING`, key, expires.Unix())
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrReplay
	}
	return tx.Commit()
}

func (s *Store) RecordAudit(ctx context.Context, e AuditEvent) error {
	if e.Action == "" || e.Outcome == "" || len(e.Detail) > 512 {
		return ErrInvalid
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO auth_audit(at,actor_id,action,outcome,detail) VALUES(?,?,?,?,?)`,
		time.Now().Unix(), e.ActorID, e.Action, e.Outcome, e.Detail)
	return err
}

func (s *Store) Audit(ctx context.Context, after int64, limit int) ([]struct {
	Sequence int64
	At       int64
	ActorID  string
	Action   string
	Outcome  string
	Detail   string
}, error) {
	if after < 0 || limit < 1 || limit > 100 {
		return nil, ErrInvalid
	}
	rows, err := s.db.QueryContext(ctx, `SELECT sequence,at,actor_id,action,outcome,detail FROM auth_audit WHERE sequence>? ORDER BY sequence LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []struct {
		Sequence int64
		At       int64
		ActorID  string
		Action   string
		Outcome  string
		Detail   string
	}
	for rows.Next() {
		var e struct {
			Sequence int64
			At       int64
			ActorID  string
			Action   string
			Outcome  string
			Detail   string
		}
		if err := rows.Scan(&e.Sequence, &e.At, &e.ActorID, &e.Action, &e.Outcome, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func isUnique(err error) bool {
	return err != nil && (contains(err.Error(), "UNIQUE constraint failed") || contains(err.Error(), "constraint failed"))
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
