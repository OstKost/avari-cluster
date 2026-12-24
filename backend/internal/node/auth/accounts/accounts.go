// Package accounts stores Admin/Web ЛК/TMA accounts, passkey credentials,
// one-time TMA replay markers and authentication audit events in Node-local
// SQLite. It never stores raw passwords, session tokens or initData.
package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound              = errors.New("account not found")
	ErrConflict              = errors.New("account conflict")
	ErrInvalid               = errors.New("invalid account input")
	ErrReplay                = errors.New("tma init data replay")
	ErrVersionConflict       = errors.New("account version conflict")
	ErrInactive              = errors.New("account is not active")
	ErrLastAdmin             = errors.New("cannot remove last active admin")
	ErrInvalidRole           = errors.New("role is not assignable in this release")
	ErrLinkTokenInvalid      = errors.New("telegram link token invalid")
	ErrLinkTokenExpired      = errors.New("telegram link token expired")
	ErrLoginTokenInvalid     = errors.New("telegram login token invalid")
	ErrLoginTokenExpired     = errors.New("telegram login token expired")
	ErrTelegramAlreadyBound  = errors.New("account already linked to another telegram account")
	ErrTelegramAlreadyLinked = errors.New("telegram account already linked")
)

// TelegramLinkTokenTTL is the lifetime of a one-time Telegram deep-link token.
const TelegramLinkTokenTTL = 10 * time.Minute

// TelegramLoginTokenTTL is the lifetime of a one-time Telegram bot sign-in
// request. The browser polls with a separate poll token while the bot confirms
// the Telegram user id.
const TelegramLoginTokenTTL = 10 * time.Minute

const (
	StatusPending  = "pending"
	StatusActive   = "active"
	StatusRejected = "rejected"
)

const (
	PasswordResetPending  = "pending"
	PasswordResetApproved = "approved"
	PasswordResetRejected = "rejected"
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

// PasswordReset is an administrator-approved password reset request. Only the
// Argon2id hash of the proposed new password is stored while the request is
// pending; the hash is cleared once an administrator decides the request.
type PasswordReset struct {
	RequestID      string
	ActorID        string
	Login          string
	DisplayName    string
	PasswordHash   string
	Status         string
	DecisionReason string
	DecidedBy      string
	DecidedAt      int64
	CreatedAt      int64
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
		role TEXT NOT NULL CHECK(role IN ('admin','user')),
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
	);
	CREATE TABLE IF NOT EXISTS auth_telegram_link_tokens (
		token_hash TEXT PRIMARY KEY NOT NULL,
		actor_id TEXT NOT NULL REFERENCES auth_accounts(actor_id) ON DELETE CASCADE,
		expires_at INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS auth_telegram_link_tokens_actor ON auth_telegram_link_tokens(actor_id);
	CREATE TABLE IF NOT EXISTS auth_telegram_login_tokens (
		token_hash TEXT PRIMARY KEY NOT NULL,
		poll_token_hash TEXT UNIQUE NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','approved')),
		telegram_user_id INTEGER NOT NULL DEFAULT 0,
		expires_at INTEGER NOT NULL,
		created_at INTEGER NOT NULL,
		approved_at INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX IF NOT EXISTS auth_telegram_login_tokens_expires ON auth_telegram_login_tokens(expires_at);
	CREATE TABLE IF NOT EXISTS auth_password_resets (
		request_id TEXT PRIMARY KEY NOT NULL,
		actor_id TEXT NOT NULL REFERENCES auth_accounts(actor_id) ON DELETE CASCADE,
		password_hash TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','approved','rejected')),
		decision_reason TEXT NOT NULL DEFAULT '',
		decided_by TEXT NOT NULL DEFAULT '',
		decided_at INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS auth_password_resets_actor ON auth_password_resets(actor_id);
	CREATE UNIQUE INDEX IF NOT EXISTS auth_password_resets_pending ON auth_password_resets(actor_id) WHERE status='pending';
	CREATE TABLE IF NOT EXISTS auth_mcp_tokens (
		token_id TEXT PRIMARY KEY NOT NULL,
		actor_id TEXT NOT NULL REFERENCES auth_accounts(actor_id) ON DELETE CASCADE,
		token_hash TEXT UNIQUE NOT NULL,
		name TEXT NOT NULL DEFAULT '',
		scopes TEXT NOT NULL DEFAULT '[]',
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL,
		revoked_at INTEGER NOT NULL DEFAULT 0,
		last_used_at INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX IF NOT EXISTS auth_mcp_tokens_actor ON auth_mcp_tokens(actor_id);
	CREATE TABLE IF NOT EXISTS auth_mcp_pending (
		action_id TEXT PRIMARY KEY NOT NULL,
		actor_id TEXT NOT NULL REFERENCES auth_accounts(actor_id) ON DELETE CASCADE,
		token_id TEXT NOT NULL,
		operation_id TEXT NOT NULL,
		tool TEXT NOT NULL,
		target_id TEXT NOT NULL DEFAULT '',
		params_json TEXT NOT NULL,
		params_digest TEXT NOT NULL,
		summary TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','executing','applied','accepted','rejected','failed','expired')),
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL,
		notified_at INTEGER NOT NULL DEFAULT 0,
		decided_at INTEGER NOT NULL DEFAULT 0,
		decided_by TEXT NOT NULL DEFAULT '',
		result_json TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS auth_mcp_pending_status ON auth_mcp_pending(status, expires_at);
	CREATE UNIQUE INDEX IF NOT EXISTS auth_mcp_pending_operation ON auth_mcp_pending(actor_id, operation_id);`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize auth schema: %w", err)
	}
	if err := migrateAccountColumns(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate auth schema: %w", err)
	}
	if err := migrateLegacyRoles(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate auth roles: %w", err)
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

// migrateLegacyRoles collapses the old web-admin/desktop-admin account roles
// into the single admin role. SQLite cannot alter a CHECK constraint in place,
// so the accounts table is rebuilt once with foreign keys disabled and the
// existing rows are preserved.
func migrateLegacyRoles(db *sql.DB) error {
	var schema string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='auth_accounts'`).Scan(&schema); err != nil {
		return err
	}
	if !strings.Contains(schema, "web-admin") && !strings.Contains(schema, "desktop-admin") {
		return nil
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer db.Exec(`PRAGMA foreign_keys=ON`)
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TABLE auth_accounts_migrated (
		actor_id TEXT PRIMARY KEY NOT NULL,
		login TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL DEFAULT '',
		role TEXT NOT NULL CHECK(role IN ('admin','user')),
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
	)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO auth_accounts_migrated(
		actor_id,login,password_hash,role,telegram_user_id,status,display_name,self_registered,
		decision_reason,decided_by,decided_at,role_version,created_at,updated_at)
		SELECT actor_id,login,password_hash,
			CASE WHEN role IN ('web-admin','desktop-admin') THEN 'admin' ELSE role END,
			telegram_user_id,status,display_name,self_registered,decision_reason,decided_by,decided_at,
			role_version,created_at,updated_at
		FROM auth_accounts`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DROP TABLE auth_accounts`); err != nil {
		return err
	}
	if _, err := tx.Exec(`ALTER TABLE auth_accounts_migrated RENAME TO auth_accounts`); err != nil {
		return err
	}
	return tx.Commit()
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
		(a.Role == "admin" || a.Role == "user") &&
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

// ListRegistrations returns self-registered accounts for Admin approval.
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

// ListAccounts returns all auth accounts for the Admin roles view.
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
// Only user and admin are assignable in the first release. Removing the
// last active admin is rejected.
func (s *Store) SetRole(ctx context.Context, actorID, newRole string, expectedVersion uint64) (Account, error) {
	if actorID == "" || len(actorID) > 128 || expectedVersion == 0 || (newRole != "user" && newRole != "admin") {
		if newRole != "user" && newRole != "admin" {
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
	if a.Role == "admin" && newRole != "admin" {
		var other int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM auth_accounts WHERE role='admin' AND status='active' AND actor_id<>?`, actorID).Scan(&other); err != nil {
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

const passwordResetColumns = `r.request_id,r.actor_id,a.login,a.display_name,r.password_hash,r.status,r.decision_reason,r.decided_by,r.decided_at,r.created_at`

func scanPasswordResetRow(row rowScanner) (PasswordReset, error) {
	var r PasswordReset
	err := row.Scan(&r.RequestID, &r.ActorID, &r.Login, &r.DisplayName, &r.PasswordHash, &r.Status, &r.DecisionReason, &r.DecidedBy, &r.DecidedAt, &r.CreatedAt)
	return r, err
}

// CreatePasswordReset stores a pending password reset request for an active
// account. A new request from the same account replaces the proposed hash of
// an existing pending request instead of creating a duplicate.
func (s *Store) CreatePasswordReset(ctx context.Context, actorID, hash string) (PasswordReset, error) {
	if actorID == "" || len(actorID) > 128 || hash == "" {
		return PasswordReset{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PasswordReset{}, err
	}
	defer tx.Rollback()
	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM auth_accounts WHERE actor_id=?`, actorID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return PasswordReset{}, ErrNotFound
	}
	if err != nil {
		return PasswordReset{}, err
	}
	if status != StatusActive {
		return PasswordReset{}, ErrInactive
	}
	now := time.Now().Unix()
	var requestID string
	err = tx.QueryRowContext(ctx, `SELECT request_id FROM auth_password_resets WHERE actor_id=? AND status=?`, actorID, PasswordResetPending).Scan(&requestID)
	switch {
	case err == nil:
		if _, err := tx.ExecContext(ctx, `UPDATE auth_password_resets SET password_hash=?,decision_reason='',decided_by='',decided_at=0,created_at=?,updated_at=? WHERE request_id=? AND status=?`,
			hash, now, now, requestID, PasswordResetPending); err != nil {
			return PasswordReset{}, err
		}
	case errors.Is(err, sql.ErrNoRows):
		requestID = "reset-" + rand.Text()
		if _, err := tx.ExecContext(ctx, `INSERT INTO auth_password_resets(request_id,actor_id,password_hash,status,created_at,updated_at) VALUES(?,?,?,?,?,?)`,
			requestID, actorID, hash, PasswordResetPending, now, now); err != nil {
			return PasswordReset{}, err
		}
	default:
		return PasswordReset{}, err
	}
	if err := tx.Commit(); err != nil {
		return PasswordReset{}, err
	}
	return s.FindPasswordReset(ctx, requestID)
}

func (s *Store) FindPasswordReset(ctx context.Context, requestID string) (PasswordReset, error) {
	if requestID == "" || len(requestID) > 128 {
		return PasswordReset{}, ErrInvalid
	}
	r, err := scanPasswordResetRow(s.db.QueryRowContext(ctx, `SELECT `+passwordResetColumns+`
		FROM auth_password_resets r JOIN auth_accounts a ON a.actor_id=r.actor_id
		WHERE r.request_id=?`, requestID))
	if errors.Is(err, sql.ErrNoRows) {
		return PasswordReset{}, ErrNotFound
	}
	if err != nil {
		return PasswordReset{}, err
	}
	return r, nil
}

// ListPasswordResets returns password reset requests for the Admin requests
// view, newest first. Callers must project only non-secret fields.
func (s *Store) ListPasswordResets(ctx context.Context) ([]PasswordReset, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+passwordResetColumns+`
		FROM auth_password_resets r JOIN auth_accounts a ON a.actor_id=r.actor_id
		ORDER BY r.created_at DESC, r.request_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PasswordReset
	for rows.Next() {
		r, err := scanPasswordResetRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DecidePasswordReset approves or rejects a pending password reset request.
// Approval atomically replaces the account password hash; the proposed hash is
// cleared for both terminal decisions. Repeating the same decision is
// idempotent; the opposite decision returns ErrConflict.
func (s *Store) DecidePasswordReset(ctx context.Context, requestID string, approve bool, reason, decidedBy string) (PasswordReset, bool, error) {
	if requestID == "" || len(requestID) > 128 || decidedBy == "" || len(decidedBy) > 128 || len(reason) > 512 {
		return PasswordReset{}, false, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PasswordReset{}, false, err
	}
	defer tx.Rollback()
	reset, err := scanPasswordResetRow(tx.QueryRowContext(ctx, `SELECT `+passwordResetColumns+`
		FROM auth_password_resets r JOIN auth_accounts a ON a.actor_id=r.actor_id
		WHERE r.request_id=?`, requestID))
	if errors.Is(err, sql.ErrNoRows) {
		return PasswordReset{}, false, ErrNotFound
	}
	if err != nil {
		return PasswordReset{}, false, err
	}
	target := PasswordResetRejected
	if approve {
		target = PasswordResetApproved
	}
	if reset.Status == target {
		if err := tx.Commit(); err != nil {
			return PasswordReset{}, false, err
		}
		return reset, false, nil
	}
	if reset.Status != PasswordResetPending {
		return PasswordReset{}, false, ErrConflict
	}
	var accountStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM auth_accounts WHERE actor_id=?`, reset.ActorID).Scan(&accountStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PasswordReset{}, false, ErrNotFound
		}
		return PasswordReset{}, false, err
	}
	if accountStatus != StatusActive {
		return PasswordReset{}, false, ErrInactive
	}
	now := time.Now().Unix()
	if approve {
		if _, err := tx.ExecContext(ctx, `UPDATE auth_accounts SET password_hash=?,updated_at=? WHERE actor_id=?`,
			reset.PasswordHash, now, reset.ActorID); err != nil {
			return PasswordReset{}, false, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE auth_password_resets SET password_hash='',status=?,decision_reason=?,decided_by=?,decided_at=?,updated_at=? WHERE request_id=? AND status=?`,
		target, reason, decidedBy, now, now, requestID, PasswordResetPending); err != nil {
		return PasswordReset{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return PasswordReset{}, false, err
	}
	reset.PasswordHash = ""
	reset.Status = target
	reset.DecisionReason = reason
	reset.DecidedBy = decidedBy
	reset.DecidedAt = now
	return reset, true, nil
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

// UpdateDisplayName changes the non-unique display name of an existing
// account. Empty names are allowed and mean "no display name"; callers project
// a fallback (login/actor_id) in their own responses.
func (s *Store) UpdateDisplayName(ctx context.Context, actorID, name string) error {
	if actorID == "" || len(actorID) > 128 || len(name) > 128 || containsControl(name) {
		return ErrInvalid
	}
	res, err := s.db.ExecContext(ctx, `UPDATE auth_accounts SET display_name=?,updated_at=? WHERE actor_id=?`, name, time.Now().Unix(), actorID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func containsControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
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

// IssueTelegramLinkToken creates a single-use deep-link token for the
// authenticated account. Only the SHA-256 hash is stored; previous unused
// tokens of the same account are invalidated.
func (s *Store) IssueTelegramLinkToken(ctx context.Context, actorID string, now time.Time) (string, time.Time, error) {
	if actorID == "" {
		return "", time.Time{}, ErrInvalid
	}
	if now.IsZero() {
		now = time.Now()
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM auth_accounts WHERE actor_id=?`, actorID).Scan(&exists); err != nil || exists == 0 {
		if err != nil {
			return "", time.Time{}, err
		}
		return "", time.Time{}, ErrNotFound
	}
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return "", time.Time{}, fmt.Errorf("generate telegram link token: %w", err)
	}
	raw := base64.RawURLEncoding.EncodeToString(rawBytes)
	hash := sha256.Sum256([]byte(raw))
	expiresAt := now.UTC().Add(TelegramLinkTokenTTL)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM auth_telegram_link_tokens WHERE actor_id=?`, actorID); err != nil {
		return "", time.Time{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO auth_telegram_link_tokens(token_hash,actor_id,expires_at,created_at) VALUES(?,?,?,?)`,
		hex.EncodeToString(hash[:]), actorID, expiresAt.Unix(), now.UTC().Unix()); err != nil {
		return "", time.Time{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", time.Time{}, err
	}
	return raw, expiresAt, nil
}

// ClaimTelegramLinkToken consumes a deep-link token for a Telegram user ID
// supplied by the trusted bot. The token is always consumed on first use.
// Repeating the claim for the same already-bound Telegram ID is idempotent;
// binding another account's Telegram ID is rejected without changing state.
func (s *Store) ClaimTelegramLinkToken(ctx context.Context, raw string, telegramID int64, now time.Time) (Account, error) {
	if raw == "" || len(raw) > 128 || telegramID <= 0 {
		return Account{}, ErrInvalid
	}
	if now.IsZero() {
		now = time.Now()
	}
	hash := sha256.Sum256([]byte(raw))
	tokenHash := hex.EncodeToString(hash[:])
	var actorID string
	var expiresAt int64
	var found bool
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, err
	}
	err = tx.QueryRowContext(ctx, `SELECT actor_id,expires_at FROM auth_telegram_link_tokens WHERE token_hash=?`, tokenHash).Scan(&actorID, &expiresAt)
	if err == nil {
		found = true
		if _, delErr := tx.ExecContext(ctx, `DELETE FROM auth_telegram_link_tokens WHERE token_hash=?`, tokenHash); delErr != nil {
			tx.Rollback()
			return Account{}, delErr
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return Account{}, commitErr
		}
	} else {
		tx.Rollback()
		if !errors.Is(err, sql.ErrNoRows) {
			return Account{}, err
		}
	}
	if !found {
		return Account{}, ErrLinkTokenInvalid
	}
	if expiresAt <= now.UTC().Unix() {
		return Account{}, ErrLinkTokenExpired
	}
	acc, err := s.FindByActor(ctx, actorID)
	if err != nil {
		return Account{}, err
	}
	if acc.Status != StatusActive {
		return Account{}, ErrInactive
	}
	if acc.TelegramUserID > 0 {
		if acc.TelegramUserID == telegramID {
			return acc, nil
		}
		return Account{}, ErrTelegramAlreadyBound
	}
	if existing, err := s.FindByTelegramID(ctx, telegramID); err == nil && existing.ActorID != actorID {
		return Account{}, ErrTelegramAlreadyLinked
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return Account{}, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE auth_accounts SET telegram_user_id=?,updated_at=? WHERE actor_id=?`, telegramID, now.UTC().Unix(), actorID); err != nil {
		if isUnique(err) {
			return Account{}, ErrTelegramAlreadyLinked
		}
		return Account{}, err
	}
	return s.FindByActor(ctx, actorID)
}

// TelegramLoginStart is a one-time browser sign-in request. Token is placed in
// the bot deep link; PollToken stays in the browser and is required to exchange
// the approved request for a session.
type TelegramLoginStart struct {
	Token     string
	PollToken string
	ExpiresAt time.Time
}

func randomToken() (string, error) {
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(rawBytes), nil
}

func tokenHash(raw string) string {
	hash := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(hash[:])
}

// IssueTelegramLoginToken creates a one-time bot sign-in request. Only
// SHA-256 hashes of both secrets are stored; expired requests are pruned.
func (s *Store) IssueTelegramLoginToken(ctx context.Context, now time.Time) (TelegramLoginStart, error) {
	if now.IsZero() {
		now = time.Now()
	}
	token, err := randomToken()
	if err != nil {
		return TelegramLoginStart{}, fmt.Errorf("generate telegram login token: %w", err)
	}
	pollToken, err := randomToken()
	if err != nil {
		return TelegramLoginStart{}, fmt.Errorf("generate telegram login poll token: %w", err)
	}
	expiresAt := now.UTC().Add(TelegramLoginTokenTTL)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return TelegramLoginStart{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM auth_telegram_login_tokens WHERE expires_at <= ?`, now.UTC().Unix()); err != nil {
		return TelegramLoginStart{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO auth_telegram_login_tokens(token_hash,poll_token_hash,status,telegram_user_id,expires_at,created_at)
		VALUES(?,?,'pending',0,?,?)`, tokenHash(token), tokenHash(pollToken), expiresAt.Unix(), now.UTC().Unix()); err != nil {
		return TelegramLoginStart{}, err
	}
	if err := tx.Commit(); err != nil {
		return TelegramLoginStart{}, err
	}
	return TelegramLoginStart{Token: token, PollToken: pollToken, ExpiresAt: expiresAt}, nil
}

// ClaimTelegramLoginToken approves a pending sign-in request for the Telegram
// user id supplied by the trusted bot. The request is consumed on any terminal
// outcome: invalid account bindings reject and delete it; an approved request
// remains available for exactly one browser exchange.
func (s *Store) ClaimTelegramLoginToken(ctx context.Context, raw string, telegramID int64, now time.Time) (Account, error) {
	if raw == "" || len(raw) > 128 || telegramID <= 0 {
		return Account{}, ErrInvalid
	}
	if now.IsZero() {
		now = time.Now()
	}
	hash := tokenHash(raw)
	var status string
	var expiresAt int64
	err := s.db.QueryRowContext(ctx, `SELECT status,expires_at FROM auth_telegram_login_tokens WHERE token_hash=?`, hash).Scan(&status, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrLoginTokenInvalid
	}
	if err != nil {
		return Account{}, err
	}
	if expiresAt <= now.UTC().Unix() {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM auth_telegram_login_tokens WHERE token_hash=?`, hash)
		return Account{}, ErrLoginTokenExpired
	}
	if status != "pending" {
		return Account{}, ErrLoginTokenInvalid
	}
	acc, err := s.FindByTelegramID(ctx, telegramID)
	if err != nil {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM auth_telegram_login_tokens WHERE token_hash=?`, hash)
		if errors.Is(err, ErrNotFound) {
			return Account{}, ErrNotFound
		}
		return Account{}, err
	}
	if acc.Status != StatusActive {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM auth_telegram_login_tokens WHERE token_hash=?`, hash)
		return Account{}, ErrInactive
	}
	res, err := s.db.ExecContext(ctx, `UPDATE auth_telegram_login_tokens
		SET status='approved',telegram_user_id=?,approved_at=?
		WHERE token_hash=? AND status='pending' AND expires_at>?`,
		telegramID, now.UTC().Unix(), hash, now.UTC().Unix())
	if err != nil {
		return Account{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Account{}, ErrLoginTokenInvalid
	}
	return acc, nil
}

// ExchangeTelegramLoginToken polls a sign-in request with both browser
// secrets. Pending returns pending=true with no error. An approved request is
// consumed atomically and returns the bound account for a single session
// issuance. Invalid, mismatched and reused credentials all return the same
// ErrLoginTokenInvalid error.
func (s *Store) ExchangeTelegramLoginToken(ctx context.Context, rawToken, rawPollToken string, now time.Time) (bool, Account, error) {
	if rawToken == "" || len(rawToken) > 128 || rawPollToken == "" || len(rawPollToken) > 128 {
		return false, Account{}, ErrInvalid
	}
	if now.IsZero() {
		now = time.Now()
	}
	hash := tokenHash(rawToken)
	pollHash := tokenHash(rawPollToken)
	var status string
	var telegramID int64
	var expiresAt int64
	err := s.db.QueryRowContext(ctx, `SELECT status,telegram_user_id,expires_at
		FROM auth_telegram_login_tokens WHERE token_hash=? AND poll_token_hash=?`, hash, pollHash).
		Scan(&status, &telegramID, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, Account{}, ErrLoginTokenInvalid
	}
	if err != nil {
		return false, Account{}, err
	}
	if expiresAt <= now.UTC().Unix() {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM auth_telegram_login_tokens WHERE token_hash=?`, hash)
		return false, Account{}, ErrLoginTokenExpired
	}
	if status == "pending" {
		return true, Account{}, nil
	}
	if status != "approved" || telegramID <= 0 {
		return false, Account{}, ErrLoginTokenInvalid
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM auth_telegram_login_tokens WHERE token_hash=? AND poll_token_hash=? AND status='approved'`, hash, pollHash)
	if err != nil {
		return false, Account{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, Account{}, ErrLoginTokenInvalid
	}
	acc, err := s.FindByTelegramID(ctx, telegramID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, Account{}, ErrNotFound
		}
		return false, Account{}, err
	}
	if acc.Status != StatusActive {
		return false, Account{}, ErrInactive
	}
	return false, acc, nil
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
