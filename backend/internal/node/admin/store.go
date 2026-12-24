// Package admin implements the Node-local domain store for administrative
// mutations (membership, grants, nodes, cascades and limits), their durable
// operation status, audit and authority-signed handoff verification.
//
// Authority private keys never enter this package or the Node process: events
// and checkpoint tokens are verified with the pinned authority public key.
package admin

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"github.com/OstKost/avari-cluster/backend/internal/node/opstore"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

var (
	ErrInvalid       = errors.New("invalid admin request")
	ErrConflict      = errors.New("admin operation conflict")
	ErrNotFound      = errors.New("admin object not found")
	ErrForbidden     = errors.New("admin operation forbidden")
	ErrLimitExceeded = errors.New("admin limit exceeded")
	ErrUnavailable   = errors.New("admin domain unavailable")
)

const (
	StatusAccepted = string(opstore.AcceptedLocally)
	StatusApplying = string(opstore.Applying)
	StatusApplied  = string(opstore.Applied)
	StatusConflict = string(opstore.Conflict)
)

// Operation is the durable state of one admitted admin session command.
type Operation struct {
	OperationID     string          `json:"operation_id"`
	Action          string          `json:"action"`
	ActorID         string          `json:"actor_id"`
	GrantID         string          `json:"grant_id"`
	OwnerID         string          `json:"owner_id"`
	TargetID        string          `json:"target_id"`
	ExpectedVersion uint64          `json:"expected_version,omitempty"`
	Status          string          `json:"status"`
	PayloadDigest   string          `json:"payload_digest"`
	Payload         json.RawMessage `json:"payload,omitempty"`
	Result          json.RawMessage `json:"result,omitempty"`
	Error           string          `json:"error,omitempty"`
	CreatedAt       string          `json:"created_at"`
	UpdatedAt       string          `json:"updated_at"`
}

type OperationInput struct {
	OperationID     string
	Action          string
	ActorID         string
	GrantID         string
	OwnerID         string
	TargetID        string
	ExpectedVersion uint64
	PayloadDigest   string
	Payload         json.RawMessage
}

type Store struct {
	db        *sql.DB
	cluster   string
	nodeID    string
	root      ed25519.PublicKey
	now       func() time.Time
	cascade   CascadeGate
	registrar Registry
	freshness Freshness
}

// Registry is the subset of trust.SignedRegistry used by admin domains.
type Registry interface {
	ListNodes(context.Context) ([]trust.NodeRecord, error)
	ApplyMembership(context.Context, string) error
	ApplyGrantEvent(context.Context, string) error
	GrantRecord(context.Context, string) (string, string, bool, error)
}

// Open creates or opens the Node-local admin domain database.
func Open(path, cluster, nodeID string, root ed25519.PublicKey, now func() time.Time, reg Registry) (*Store, error) {
	if path == "" || cluster == "" || nodeID == "" || len(root) != ed25519.PublicKeySize {
		return nil, ErrInvalid
	}
	if now == nil {
		now = time.Now
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := &url.URL{Scheme: "file", Path: absolute}
	q := uri.Query()
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Add("_pragma", "foreign_keys(ON)")
	uri.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize admin schema: %w", err)
	}
	if err := migrateAdminSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, cluster: cluster, nodeID: nodeID, root: append(ed25519.PublicKey(nil), root...), now: now, registrar: reg}, nil
}

// migrateAdminSchema adds optional node display columns to existing admin
// databases. It is idempotent and keeps old rows readable with empty display
// fields.
func migrateAdminSchema(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(nodes)`)
	if err != nil {
		return fmt.Errorf("inspect admin nodes schema: %w", err)
	}
	columns := map[string]bool{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
			rows.Close()
			return fmt.Errorf("read admin nodes schema: %w", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("read admin nodes schema: %w", err)
	}
	rows.Close()
	for _, col := range []struct {
		name string
		ddl  string
	}{
		{"name", `ALTER TABLE nodes ADD COLUMN name TEXT NOT NULL DEFAULT ''`},
		{"country", `ALTER TABLE nodes ADD COLUMN country TEXT NOT NULL DEFAULT ''`},
	} {
		if columns[col.name] {
			continue
		}
		if _, err := db.Exec(col.ddl); err != nil {
			return fmt.Errorf("migrate admin nodes %s: %w", col.name, err)
		}
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

// Now returns the store clock used for validation and handoff templates.
func (s *Store) Now() time.Time { return s.now() }

// DiscardOperation removes a freshly created operation that failed basic
// validation before any domain state could change.
func (s *Store) DiscardOperation(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM admin_operations WHERE operation_id=? AND status=?", id, StatusAccepted)
	return err
}

const schema = `
CREATE TABLE IF NOT EXISTS admin_operations(
 operation_id TEXT PRIMARY KEY NOT NULL,
 action TEXT NOT NULL,
 actor_id TEXT NOT NULL,
 grant_id TEXT NOT NULL,
 owner_id TEXT NOT NULL,
 target_id TEXT NOT NULL,
 expected_version INTEGER NOT NULL DEFAULT 0,
 status TEXT NOT NULL CHECK(status IN ('AcceptedLocally','Applying','Applied','Conflict')),
 payload_digest TEXT NOT NULL,
 payload_json TEXT NOT NULL,
 result_json TEXT NOT NULL DEFAULT '{}',
 error TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS admin_audit(
 sequence INTEGER PRIMARY KEY AUTOINCREMENT,
 at TEXT NOT NULL,
 operation_id TEXT NOT NULL,
 actor_id TEXT NOT NULL,
 action TEXT NOT NULL,
 target TEXT NOT NULL,
 outcome TEXT NOT NULL,
 detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS admin_audit_operation ON admin_audit(operation_id, sequence);
CREATE TABLE IF NOT EXISTS admin_audit_chain(
 sequence INTEGER PRIMARY KEY CHECK(sequence=1),
 last_sequence INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO admin_audit_chain(sequence,last_sequence) VALUES(1,0);
CREATE TABLE IF NOT EXISTS memberships(
 subject TEXT PRIMARY KEY NOT NULL,
 actor_id TEXT NOT NULL DEFAULT '',
 node_id TEXT NOT NULL DEFAULT '',
 role TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('Active','Pending','Revoked','Expired')),
 note TEXT NOT NULL DEFAULT '',
 expires_at INTEGER NOT NULL DEFAULT 0,
 version INTEGER NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS membership_history(
 subject TEXT NOT NULL,
 version INTEGER NOT NULL,
 action TEXT NOT NULL,
 event_jws TEXT NOT NULL,
 actor_id TEXT NOT NULL,
 at TEXT NOT NULL,
 PRIMARY KEY(subject, version)
);
CREATE TABLE IF NOT EXISTS nodes(
 node_id TEXT PRIMARY KEY NOT NULL,
 role TEXT NOT NULL CHECK(role IN ('Entry','Exit','Owner')),
 address TEXT NOT NULL,
 access TEXT NOT NULL CHECK(access IN ('public','exclusive','admin')),
 protocols_json TEXT NOT NULL,
 name TEXT NOT NULL DEFAULT '',
 country TEXT NOT NULL DEFAULT '',
 version INTEGER NOT NULL,
 event_jws TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS node_history(
 node_id TEXT NOT NULL,
 version INTEGER NOT NULL,
 action TEXT NOT NULL,
 event_jws TEXT NOT NULL,
 actor_id TEXT NOT NULL,
 at TEXT NOT NULL,
 PRIMARY KEY(node_id, version)
);
CREATE TABLE IF NOT EXISTS limits(
 subject_type TEXT NOT NULL CHECK(subject_type IN ('role','user')),
 subject TEXT NOT NULL,
 limit_key TEXT NOT NULL,
 value INTEGER NOT NULL CHECK(value >= 0),
 version INTEGER NOT NULL,
 updated_at TEXT NOT NULL,
 PRIMARY KEY(subject_type, subject, limit_key)
);
CREATE TABLE IF NOT EXISTS cascades(
 cascade_id TEXT PRIMARY KEY NOT NULL,
 name TEXT NOT NULL,
 entry_id TEXT NOT NULL,
 exit_id TEXT NOT NULL,
 protocol TEXT NOT NULL,
 mode TEXT NOT NULL,
 status TEXT NOT NULL,
 policy_json TEXT NOT NULL,
 exits_json TEXT NOT NULL,
 version INTEGER NOT NULL,
 policy_version INTEGER NOT NULL,
 last_switch_at TEXT NOT NULL DEFAULT '',
 updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS cascade_ops(
 operation_id TEXT PRIMARY KEY NOT NULL,
 cascade_id TEXT NOT NULL,
 config_json TEXT NOT NULL,
 digest TEXT NOT NULL,
 status TEXT NOT NULL,
 observation_json TEXT NOT NULL DEFAULT '{}',
 error TEXT NOT NULL DEFAULT '',
 updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS routing_proposals(
 proposal_id TEXT PRIMARY KEY NOT NULL,
 actor_id TEXT NOT NULL,
 cascade_id TEXT NOT NULL,
 kind TEXT NOT NULL,
 value TEXT NOT NULL,
 action TEXT NOT NULL,
 note TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL CHECK(status IN ('pending','approved','rejected')),
 decided_by TEXT NOT NULL DEFAULT '',
 decided_at TEXT NOT NULL DEFAULT '',
 reason TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS routing_proposals_actor ON routing_proposals(actor_id, status);
`

func (s *Store) timestamp() string { return s.now().UTC().Format(time.RFC3339Nano) }

func (s *Store) CreateOperation(ctx context.Context, in OperationInput) (Operation, bool, error) {
	if in.OperationID == "" || in.Action == "" || in.ActorID == "" || in.OwnerID == "" || in.TargetID == "" || in.PayloadDigest == "" || len(in.Payload) == 0 || len(in.Payload) > 131072 {
		return Operation{}, false, ErrInvalid
	}
	if len(in.PayloadDigest) != sha256.Size*2 {
		return Operation{}, false, ErrInvalid
	}
	if _, err := hex.DecodeString(in.PayloadDigest); err != nil {
		return Operation{}, false, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Operation{}, false, err
	}
	defer tx.Rollback()
	existing, err := getOperationTx(ctx, tx, in.OperationID)
	if err == nil {
		if _, err := opstore.Replay(opstore.Entry{OperationID: existing.OperationID, Kind: existing.Action, ActorID: existing.ActorID, Digest: existing.PayloadDigest}, in.Action, in.ActorID, in.PayloadDigest); err != nil {
			return Operation{}, false, ErrConflict
		}
		if existing.GrantID != in.GrantID || existing.OwnerID != in.OwnerID || existing.TargetID != in.TargetID || existing.ExpectedVersion != in.ExpectedVersion {
			return Operation{}, false, ErrConflict
		}
		return existing, false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Operation{}, false, err
	}
	ts := s.timestamp()
	_, err = tx.ExecContext(ctx, `INSERT INTO admin_operations(operation_id,action,actor_id,grant_id,owner_id,target_id,expected_version,status,payload_digest,payload_json,result_json,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, in.OperationID, in.Action, in.ActorID, in.GrantID, in.OwnerID, in.TargetID, in.ExpectedVersion, StatusAccepted, in.PayloadDigest, string(in.Payload), "{}", ts, ts)
	if err != nil {
		return Operation{}, false, err
	}
	op, err := getOperationTx(ctx, tx, in.OperationID)
	if err != nil {
		return Operation{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Operation{}, false, err
	}
	return op, true, nil
}

func getOperationTx(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (Operation, error) {
	var op Operation
	var payload, result string
	err := q.QueryRowContext(ctx, `SELECT operation_id,action,actor_id,grant_id,owner_id,target_id,expected_version,status,payload_digest,payload_json,result_json,error,created_at,updated_at FROM admin_operations WHERE operation_id=?`, id).
		Scan(&op.OperationID, &op.Action, &op.ActorID, &op.GrantID, &op.OwnerID, &op.TargetID, &op.ExpectedVersion, &op.Status, &op.PayloadDigest, &payload, &result, &op.Error, &op.CreatedAt, &op.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Operation{}, ErrNotFound
	}
	if err != nil {
		return Operation{}, err
	}
	op.Payload = json.RawMessage(payload)
	op.Result = json.RawMessage(result)
	return op, nil
}

func (s *Store) Operation(ctx context.Context, id string) (Operation, error) {
	return getOperationTx(ctx, s.db, id)
}

func (s *Store) OperationStatus(ctx context.Context, id string) (string, error) {
	op, err := s.Operation(ctx, id)
	if err != nil {
		return "", err
	}
	return op.Status, nil
}

// OperationResult returns status and secret-free result/handoff for the
// session operation status endpoint.
func (s *Store) OperationResult(ctx context.Context, id string) (string, json.RawMessage, error) {
	op, err := s.Operation(ctx, id)
	if err != nil {
		return "", nil, err
	}
	return op.Status, op.Result, nil
}

func (s *Store) setOperationStatus(ctx context.Context, id, status string, result any, errorText string) error {
	raw := "{}"
	if result != nil {
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		raw = string(data)
	}
	if len(raw) > 65536 {
		return ErrInvalid
	}
	_, err := s.db.ExecContext(ctx, "UPDATE admin_operations SET status=?,result_json=?,error=?,updated_at=? WHERE operation_id=?", status, raw, errorText, s.timestamp(), id)
	return err
}

// Complete marks an admitted operation Applied and appends an audit entry.
func (s *Store) Complete(ctx context.Context, id, detail string, result any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	op, err := getOperationTx(ctx, tx, id)
	if err != nil {
		return err
	}
	raw := "{}"
	if result != nil {
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		raw = string(data)
	}
	if len(raw) > 65536 {
		return ErrInvalid
	}
	if _, err := tx.ExecContext(ctx, "UPDATE admin_operations SET status=?,result_json=?,error='',updated_at=? WHERE operation_id=?", StatusApplied, raw, s.timestamp(), id); err != nil {
		return err
	}
	if err := recordAuditTx(ctx, tx, s.now(), op.OperationID, op.ActorID, op.Action, op.TargetID, StatusApplied, detail); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) FailOperation(ctx context.Context, id, status, detail string) error {
	if status != StatusConflict && status != StatusApplying && status != StatusAccepted || !opstore.Status(status).Valid() {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	op, err := getOperationTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if op.Status == status {
		return nil
	}
	if op.Status == StatusApplied {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, "UPDATE admin_operations SET status=?,error=?,updated_at=? WHERE operation_id=?", status, detail, s.timestamp(), id); err != nil {
		return err
	}
	if err := recordAuditTx(ctx, tx, s.now(), op.OperationID, op.ActorID, op.Action, op.TargetID, status, detail); err != nil {
		return err
	}
	return tx.Commit()
}

// AuditEntry is a secret-free administrative audit row.
type AuditEntry struct {
	Sequence    int64  `json:"sequence"`
	At          string `json:"at"`
	OperationID string `json:"operation_id"`
	ActorID     string `json:"actor_id"`
	Action      string `json:"action"`
	Target      string `json:"target"`
	Outcome     string `json:"outcome"`
	Detail      string `json:"detail,omitempty"`
}

func (s *Store) RecordAudit(ctx context.Context, operationID, actorID, action, target, outcome, detail string) error {
	return recordAuditTx(ctx, s.db, s.now(), operationID, actorID, action, target, outcome, detail)
}

func recordAuditTx(ctx context.Context, tx interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, now time.Time, operationID, actorID, action, target, outcome, detail string) error {
	if len(detail) > 512 {
		detail = detail[:512]
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO admin_audit(at,operation_id,actor_id,action,target,outcome,detail) VALUES(?,?,?,?,?,?,?)",
		now.UTC().Format(time.RFC3339Nano), operationID, actorID, action, target, outcome, detail)
	return err
}

func (s *Store) ListAudit(ctx context.Context, operationID string, limit int) ([]AuditEntry, error) {
	if operationID == "" || limit < 1 || limit > 100 {
		return nil, ErrInvalid
	}
	rows, err := s.db.QueryContext(ctx, "SELECT sequence,at,operation_id,actor_id,action,target,outcome,detail FROM admin_audit WHERE operation_id=? ORDER BY sequence LIMIT ?", operationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.Sequence, &e.At, &e.OperationID, &e.ActorID, &e.Action, &e.Target, &e.Outcome, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
