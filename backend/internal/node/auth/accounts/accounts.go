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
	ErrNotFound        = errors.New("account not found")
	ErrConflict        = errors.New("account conflict")
	ErrInvalid         = errors.New("invalid account input")
	ErrReplay          = errors.New("tma init data replay")
	ErrVersionConflict = errors.New("account version conflict")
	ErrInactive        = errors.New("account is not active")
	ErrLastAdmin       = errors.New("cannot remove last active web-admin")
	ErrInvalidRole     = errors.New("role is not assignable in this release")
)

const (
	StatusPending  = "pending"
	StatusActive   = "active"
	StatusRejected = "rejected"
)

type Account struct {
	ActorID        string
	Login          string
	PasswordHash   string
	Role           string
	TelegramUserID int64
	Status         string
	DisplayName    string
	SelfRegistered bool
	DecisionReason string
	DecidedBy      string
	DecidedAt      int64
	CreatedAt      int64
	RoleVersion    int64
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
		status TEXT NOT NULL DEFAULT 'active',
		display_name TEXT NOT NULL DEFAULT '',
		self_registered INTEGER NOT NULL DEFAULT 0,
		decision_reason TEXT NOT NULL DEFAULT '',
		decided_by TEXT NOT NULL DEFAULT '',
		decided_at INTEGER NOT NULL DEFAULT 0,
		role_version INTEGER NOT NULL DEFAULT 1,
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
	if err := migrateAccountColumns(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate auth schema: %w", err)
	}
	return s, nil
}

func migrateAccountColumns(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(auth_accounts)`)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		have[name] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	columns := []struct{ name, ddl string }{
		{"status", "ALTER TABLE auth_accounts ADD COLUMN status TEXT NOT NULL DEFAULT 'active'"},
		{"display_name", "ALTER TABLE auth_accounts ADD COLUMN display_name TEXT NOT NULL DEFAULT ''"},
		{"self_registered", "ALTER TABLE auth_accounts ADD COLUMN self_registered INTEGER NOT NULL DEFAULT 0"},
		{"decision_reason", "ALTER TABLE auth_accounts ADD COLUMN decision_reason TEXT NOT NULL DEFAULT ''"},
		{"decided_by", "ALTER TABLE auth_accounts ADD COLUMN decided_by TEXT NOT NULL DEFAULT ''"},
		{"decided_at", "ALTER TABLE auth_accounts ADD COLUMN decided_at INTEGER NOT NULL DEFAULT 0"},
		{"role_version", "ALTER TABLE auth_accounts ADD COLUMN role_version INTEGER NOT NULL DEFAULT 1"},
	}
	for _, col := range columns {
		if have[col.name] {
			continue
		}
		if _, err := db.Exec(col.ddl); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

func validAccount(a Account) bool {
	status := a.Status
	if status == "" {
		status = StatusActive
	}
	if status != StatusPending && status != StatusActive && status != StatusRejected {
		return false
	}
	if status != StatusActive && a.Role != "user" {
		return false
	}
	return a.ActorID != "" && len(a.ActorID) <= 128 && a.Login != "" && len(a.Login) <= 128 &&
		(a.Role == "web-admin" || a.Role == "desktop-admin" || a.Role == "user") &&
		len(a.DisplayName) <= 128 && len(a.DecisionReason) <= 512 && len(a.DecidedBy) <= 128
}

func (s *Store) Create(ctx context.Context, a Account) error {
	if a.Status == "" {
		a.Status = StatusActive
	}
	if !validAccount(a) || a.TelegramUserID < 0 {
		return ErrInvalid
	}
	now := time.Now().Unix()
	var tg any
	if a.TelegramUserID > 0 {
		tg = a.TelegramUserID
	}
	selfRegistered := 0
	if a.SelfRegistered {
		selfRegistered = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO auth_accounts(actor_id,login,password_hash,role,telegram_user_id,status,display_name,self_registered,decision_reason,decided_by,decided_at,role_version,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, a.ActorID, a.Login, a.PasswordHash, a.Role, tg, a.Status, a.DisplayName, selfRegistered, a.DecisionReason, a.DecidedBy, a.DecidedAt, 1, now, now)
	if err != nil {
		if isUnique(err) {
			return ErrConflict
		}
		return err
	}
	return nil
}

// CreatePending creates a self-registered account that cannot log in until an
// administrator approves it.
func (s *Store) CreatePending(ctx context.Context, a Account) error {
	a.Role = "user"
	a.Status = StatusPending
	a.SelfRegistered = true
	a.DecisionReason = ""
	a.DecidedBy = ""
	a.DecidedAt = 0
	return s.Create(ctx, a)
}

// ListRegistrations returns self-registered accounts for Web Admin approval.
func (s *Store) ListRegistrations(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+accountColumns+`
		FROM auth_accounts WHERE self_registered=1 ORDER BY created_at DESC, actor_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		a, err := scanAccountRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListAccounts returns all auth accounts for the Web Admin roles view.
// Callers must project only non-secret fields.
func (s *Store) ListAccounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+accountColumns+`
		FROM auth_accounts ORDER BY login, actor_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		a, err := scanAccountRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SetRole changes an existing active account role with optimistic concurrency.
// Only user and web-admin are assignable in the first release. Removing the
// last active web-admin is rejected.
func (s *Store) SetRole(ctx context.Context, actorID, newRole string, expectedVersion uint64) (Account, error) {
	if actorID == "" || len(actorID) > 128 || expectedVersion == 0 || (newRole != "user" && newRole != "web-admin") {
		if newRole != "user" && newRole != "web-admin" {
			return Account{}, ErrInvalidRole
		}
		return Account{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, err
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM auth_accounts WHERE actor_id=?`, actorID)
	a, err := scanAccountRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, err
	}
	if a.Status != StatusActive {
		return Account{}, ErrInactive
	}
	if uint64(a.RoleVersion) != expectedVersion {
		return Account{}, ErrVersionConflict
	}
	if a.Role == newRole {
		if err := tx.Commit(); err != nil {
			return Account{}, err
		}
		return a, nil
	}
	if a.Role == "web-admin" && newRole != "web-admin" {
		var other int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM auth_accounts WHERE role='web-admin' AND status='active' AND actor_id<>?`, actorID).Scan(&other); err != nil {
			return Account{}, err
		}
		if other == 0 {
			return Account{}, ErrLastAdmin
		}
	}
	now := time.Now().Unix()
	res, err := tx.ExecContext(ctx, `UPDATE auth_accounts SET role=?,role_version=role_version+1,updated_at=? WHERE actor_id=? AND role_version=? AND status='active'`,
		newRole, now, actorID, expectedVersion)
	if err != nil {
		return Account{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Account{}, ErrVersionConflict
	}
	a.Role = newRole
	a.RoleVersion++
	if err := tx.Commit(); err != nil {
		return Account{}, err
	}
	return a, nil
}

// DecideRegistration activates or rejects a pending self-registration. The// DecideRegistration activates or rejects a pending self-registration. The
// operation is idempotent for the same terminal decision and conflicts when
// the opposite decision was already applied.
func (s *Store) DecideRegistration(ctx context.Context, actorID string, approve bool, reason, decidedBy string) (Account, error) {
	if actorID == "" || len(actorID) > 128 || decidedBy == "" || len(decidedBy) > 128 || len(reason) > 512 {
		return Account{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, err
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `SELECT `+accountColumns+`
		FROM auth_accounts WHERE actor_id=? AND self_registered=1`, actorID)
	a, err := scanAccountRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, err
	}
	target := StatusRejected
	if approve {
		target = StatusActive
	}
	if a.Status == target {
		if err := tx.Commit(); err != nil {
			return Account{}, err
		}
		return a, nil
	}
	if a.Status != StatusPending {
		return Account{}, ErrConflict
	}
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `UPDATE auth_accounts SET status=?,role='user',decision_reason=?,decided_by=?,decided_at=?,updated_at=? WHERE actor_id=? AND status=?`,
		target, reason, decidedBy, now, now, actorID, StatusPending); err != nil {
		return Account{}, err
	}
	a.Status = target
	a.Role = "user"
	a.DecisionReason = reason
	a.DecidedBy = decidedBy
	a.DecidedAt = now
	if err := tx.Commit(); err != nil {
		return Account{}, err
	}
	return a, nil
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

const accountColumns = `actor_id,login,password_hash,role,COALESCE(telegram_user_id,0),status,display_name,self_registered,decision_reason,decided_by,decided_at,role_version,created_at`

func (s *Store) FindByLogin(ctx context.Context, login string) (Account, error) {
	if login == "" {
		return Account{}, ErrNotFound
	}
	return scanAccount(s.db.QueryRowContext(ctx, `SELECT `+accountColumns+`
		FROM auth_accounts WHERE login=?`, login))
}

func (s *Store) FindByActor(ctx context.Context, actorID string) (Account, error) {
	if actorID == "" {
		return Account{}, ErrNotFound
	}
	return scanAccount(s.db.QueryRowContext(ctx, `SELECT `+accountColumns+`
		FROM auth_accounts WHERE actor_id=?`, actorID))
}

func (s *Store) FindByTelegramID(ctx context.Context, id int64) (Account, error) {
	if id <= 0 {
		return Account{}, ErrNotFound
	}
	return scanAccount(s.db.QueryRowContext(ctx, `SELECT `+accountColumns+`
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
	a, err := scanAccountRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, err
	}
	return a, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAccountRow(row rowScanner) (Account, error) {
	var a Account
	var selfRegistered int
	err := row.Scan(&a.ActorID, &a.Login, &a.PasswordHash, &a.Role, &a.TelegramUserID, &a.Status, &a.DisplayName, &selfRegistered, &a.DecisionReason, &a.DecidedBy, &a.DecidedAt, &a.RoleVersion, &a.CreatedAt)
	if err != nil {
		return Account{}, err
	}
	a.SelfRegistered = selfRegistered != 0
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
