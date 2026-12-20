package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

const snapshotSchema = `
CREATE TABLE confirmed_feed(seq INTEGER PRIMARY KEY AUTOINCREMENT,owner TEXT NOT NULL,id TEXT NOT NULL,data TEXT NOT NULL,UNIQUE(owner,id));
INSERT OR REPLACE INTO confirmed_feed(owner,id,data)
 SELECT json_extract(profile_json,'$.OwnerID'), json_extract(profile_json,'$.ID'),profile_json FROM runtime_jobs WHERE status='Applied' ORDER BY json_extract(profile_json,'$.Version'),rowid;
CREATE TRIGGER publish_confirmation AFTER UPDATE OF status ON runtime_jobs
 WHEN NEW.status='Applied' AND OLD.status!='Applied'
 BEGIN
 SELECT RAISE(ABORT,'remote owner') WHERE EXISTS(
 SELECT 1 FROM confirmed_progress WHERE owner=json_extract(NEW.profile_json,'$.OwnerID'));
 SELECT RAISE(ABORT,'stale runtime confirmation') WHERE EXISTS(
 SELECT 1 FROM confirmed_feed WHERE owner=json_extract(NEW.profile_json,'$.OwnerID')
 AND id=json_extract(NEW.profile_json,'$.ID')
 AND json_extract(data,'$.Version') >= json_extract(NEW.profile_json,'$.Version'));
 INSERT OR REPLACE INTO confirmed_feed(owner,id,data) VALUES(json_extract(NEW.profile_json,'$.OwnerID'),json_extract(NEW.profile_json,'$.ID'),NEW.profile_json);
 END;
CREATE TABLE confirmed_remote(owner TEXT NOT NULL,id TEXT NOT NULL,data TEXT NOT NULL,PRIMARY KEY(owner,id));
CREATE TABLE confirmed_progress(owner TEXT PRIMARY KEY,cursor INTEGER NOT NULL,head INTEGER NOT NULL);
PRAGMA user_version=6;`

// Snapshot pages a live latest-state feed. A replacement gets a new sequence
// and removes its older row. Head may advance between pages, so pinning it
// would strand readers when a pending row is replaced by a revocation.
func (s *Store) Snapshot(ctx context.Context, owner string, after int64, limit int) (profiles.Snapshot, error) {
	p := profiles.Snapshot{Owner: owner, After: after}
	if limit < 1 || limit > 16 || after < 0 {
		return p, profiles.ErrInvalid
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return p, e
	}
	defer tx.Rollback()
	if e = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM confirmed_feed WHERE owner=?", owner).Scan(&p.Head); e != nil {
		return p, e
	}
	rows, e := tx.QueryContext(ctx, "SELECT seq,data FROM confirmed_feed WHERE owner=? AND seq>? ORDER BY seq LIMIT ?", owner, after, limit)
	if e != nil {
		return p, e
	}
	defer rows.Close()
	for rows.Next() {
		var r profiles.SnapshotRow
		var data string
		if e = rows.Scan(&r.Sequence, &data); e != nil {
			return p, e
		}
		if e = json.Unmarshal([]byte(data), &r.Profile); e != nil {
			return p, e
		}
		p.Rows = append(p.Rows, r)
	}
	if e = rows.Err(); e != nil {
		return p, e
	}
	if !p.Valid(limit) {
		return p, ErrDecisionMismatch
	}
	return p, nil
}
func (s *Store) SnapshotCursor(ctx context.Context, owner string) (int64, error) {
	var n int64
	e := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(cursor),0) FROM confirmed_progress WHERE owner=?", owner).Scan(&n)
	return n, e
}

// ImportSnapshot requires a page authenticated by the caller against its Owner.
func (s *Store) ImportSnapshot(ctx context.Context, p profiles.Snapshot, limit int) error {
	if !p.Valid(limit) {
		return profiles.ErrInvalid
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var local bool
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM confirmed_feed WHERE owner=?)", p.Owner).Scan(&local); e != nil {
		return e
	}
	if local {
		return ErrDecisionMismatch
	}
	var cursor, head int64
	if e = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(cursor),0),COALESCE(MAX(head),0) FROM confirmed_progress WHERE owner=?", p.Owner).Scan(&cursor, &head); e != nil {
		return e
	}
	if p.After != cursor || p.Head < head {
		return ErrDecisionMismatch
	}
	if len(p.Rows) == 0 {
		return nil
	}
	for _, r := range p.Rows {
		v := r.Profile
		var data string
		e = tx.QueryRowContext(ctx, "SELECT data FROM confirmed_remote WHERE owner=? AND id=?", p.Owner, v.ID).Scan(&data)
		if e == nil {
			var old profiles.Profile
			if json.Unmarshal([]byte(data), &old) != nil || old.ID != v.ID || old.OwnerID != p.Owner || !old.ValidConfirmed() || old.Version >= v.Version || !v.RotationFollows(old) || old.Revoked || old.Protocol != v.Protocol {
				return ErrDecisionMismatch
			}
		} else if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		raw, e := json.Marshal(v)
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "INSERT OR REPLACE INTO confirmed_remote VALUES(?,?,?)", p.Owner, v.ID, string(raw)); e != nil {
			return e
		}
		cursor = r.Sequence
	}
	if _, e = tx.ExecContext(ctx, "INSERT OR REPLACE INTO confirmed_progress VALUES(?,?,?)", p.Owner, cursor, p.Head); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) Confirmed(ctx context.Context, owner, id string) (profiles.Profile, error) {
	var v profiles.Profile
	var raw string
	e := s.db.QueryRowContext(ctx, "SELECT data FROM confirmed_feed WHERE owner=? AND id=? UNION ALL SELECT data FROM confirmed_remote WHERE owner=? AND id=?", owner, id, owner, id).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if e != nil {
		return v, e
	}
	if json.Unmarshal([]byte(raw), &v) != nil || v.ID != id || v.OwnerID != owner || !v.ValidConfirmed() {
		return profiles.Profile{}, ErrDecisionMismatch
	}
	return v, nil
}

func validateAppliedProfiles(tx *sql.Tx) error {
	rows, err := tx.Query("SELECT profile_json FROM runtime_jobs WHERE status='Applied'")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var v profiles.Profile
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if json.Unmarshal([]byte(raw), &v) != nil || !v.ValidConfirmed() || len(v.ID) > 128 || len(v.OwnerID) > 128 || len(v.Protocol) > 128 {
			return ErrDecisionMismatch
		}
	}
	return rows.Err()
}
