package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

const auditSchema = `
CREATE TABLE operation_audit(
 sequence INTEGER PRIMARY KEY AUTOINCREMENT,
 at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 operation TEXT NOT NULL,profile TEXT NOT NULL,owner TEXT NOT NULL,
 actor TEXT NOT NULL, action TEXT NOT NULL CHECK(action IN ('create','revoke')),
 stage TEXT NOT NULL CHECK(stage IN ('admission','decision','runtime','recovery','import-decision','import-runtime')),
 outcome TEXT NOT NULL CHECK(outcome IN ('AcceptedLocally','Applying','Applied','Conflict','Denied','NotOwner','Reuse'))
);
CREATE INDEX audit_lookup ON operation_audit(operation,sequence);
PRAGMA user_version=5;`

type AuditEvent struct {
	Sequence  int64  `json:"sequence"`
	At        string `json:"at"`
	Operation string `json:"operation_sha256"`
	Profile   string `json:"profile_sha256"`
	Owner     string `json:"owner_sha256"`
	Actor     string `json:"actor_sha256,omitempty"`
	Action    string `json:"action"`
	Stage     string `json:"stage"`
	Outcome   string `json:"outcome"`
}

func auditID(id string) string {
	digest := sha256.Sum256([]byte(id))
	return hex.EncodeToString(digest[:])
}

type auditWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func record(ctx context.Context, w auditWriter, cmd profiles.Command, actor, stage, outcome string) error {
	_, err := w.ExecContext(ctx, "INSERT INTO operation_audit(operation,profile,owner,actor,action,stage,outcome) VALUES(?,?,?,?,?,?,?)", auditID(cmd.OperationID), auditID(cmd.ProfileID), auditID(cmd.OwnerID), actor, cmd.Kind, stage, outcome)
	return err
}
func (s *Store) RecordDenial(ctx context.Context, cmd profiles.Command, stage, outcome string) error {
	if outcome != "Denied" && outcome != "NotOwner" && outcome != "Reuse" {
		return profiles.ErrInvalid
	}
	return record(ctx, s.db, cmd, "", stage, outcome)
}

// Use only the original successful admission for attribution. A legacy
// operation may have no such record and must retain an unknown actor.
func transition(ctx context.Context, conn *sql.Conn, id, stage string, status Status) error {
	var raw, actor string
	err := conn.QueryRowContext(ctx, `SELECT command_json, COALESCE(
 (SELECT actor FROM operation_audit WHERE operation=? AND stage='admission' AND outcome='AcceptedLocally' LIMIT 1),'')
 FROM operations WHERE operation_id=?`, auditID(id), id).Scan(&raw, &actor)
	if err != nil {
		return err
	}
	var cmd profiles.Command
	if err := json.Unmarshal([]byte(raw), &cmd); err != nil {
		return err
	}
	outcome := string(status)
	if status == Rejected {
		outcome = "Denied"
	}
	return record(ctx, conn, cmd, actor, stage, outcome)
}

func (s *Store) Audit(ctx context.Context, id string, after int64, limit int) ([]AuditEvent, error) {
	if id == "" || after < 0 || limit < 1 || limit > 100 {
		return nil, profiles.ErrInvalid
	}
	rows, e := s.db.QueryContext(ctx, `SELECT sequence,at,operation,profile,owner,actor,action,stage,outcome FROM operation_audit WHERE operation=? AND sequence>? ORDER BY sequence LIMIT ?`, auditID(id), after, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	events := make([]AuditEvent, 0, limit)
	for rows.Next() {
		var r AuditEvent
		if err := rows.Scan(&r.Sequence, &r.At, &r.Operation, &r.Profile, &r.Owner, &r.Actor, &r.Action, &r.Stage, &r.Outcome); err != nil {
			return nil, err
		}
		events = append(events, r)
	}
	return events, rows.Err()
}

const auditV9 = `
ALTER TABLE operation_audit RENAME TO audit_previous;
DROP INDEX audit_lookup;

CREATE TABLE operation_audit(
 sequence INTEGER PRIMARY KEY AUTOINCREMENT,
 at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 operation TEXT NOT NULL,profile TEXT NOT NULL,owner TEXT NOT NULL,
 actor TEXT NOT NULL, action TEXT NOT NULL CHECK(action IN ('create','revoke','block','unblock','rotate')),
 stage TEXT NOT NULL CHECK(stage IN ('admission','decision','runtime','recovery','import-decision','import-runtime')),
 outcome TEXT NOT NULL CHECK(outcome IN ('AcceptedLocally','Applying','Applied','Failed','Conflict','Denied','NotOwner','Reuse'))
);
CREATE INDEX audit_lookup ON operation_audit(operation,sequence);

INSERT INTO operation_audit SELECT * FROM audit_previous ORDER BY sequence;
DROP TABLE audit_previous;
PRAGMA user_version=9;`
