package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

var errUnsafeSnapshot = errors.New("owner state incomplete or inconsistent")

// MaintenanceSnapshot reads existing state without creating or migrating it.
// The caller holds the Node lock through the subsequent Observe calls.
func MaintenanceSnapshot(ctx context.Context, path, owner string) ([]profiles.Profile, error) {
	if !filepath.IsAbs(path) || owner == "" {
		return nil, errUnsafeSnapshot
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 10 {
		return nil, errUnsafeSnapshot
	}
	// A queued local command may already be a revocation. Never report a
	// match against an older applied generation while its outcome is pending.
	var pending int
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM operations o LEFT JOIN runtime_jobs j ON o.operation_id=j.operation_id
 WHERE coalesce(json_extract(command_json,'$.OwnerID'),'')=''
 OR (json_extract(command_json,'$.OwnerID')=? AND
 (o.status NOT IN ('Applied','Rejected','Conflict') OR (o.status='Applied' AND j.operation_id IS NULL))))`, owner).Scan(&pending); err != nil || pending != 0 {
		return nil, errUnsafeSnapshot
	}
	latest := map[string]profiles.Profile{}
	jobs, err := tx.QueryContext(ctx, `SELECT j.status,j.profile_json,o.status FROM runtime_jobs j
 LEFT JOIN operations o ON j.operation_id=o.operation_id ORDER BY j.rowid`)
	if err != nil {
		return nil, err
	}
	defer jobs.Close()
	for jobs.Next() {
		var status, raw, op string
		var p profiles.Profile
		if jobs.Scan(&status, &raw, &op) != nil || status != "Applied" || op != "Applied" || json.Unmarshal([]byte(raw), &p) != nil || !p.ValidConfirmed() || p.OwnerID != owner {
			return nil, errUnsafeSnapshot
		}
		prev := latest[p.ID]
		if prev.Revoked || p.Version != prev.Version+1 || prev.Version != 0 && prev.Protocol != p.Protocol {
			return nil, errUnsafeSnapshot
		}
		latest[p.ID] = p
	}
	if err = jobs.Err(); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT profile_id,profile_json FROM profiles ORDER BY profile_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []profiles.Profile
	for rows.Next() {
		var id, raw string
		var p profiles.Profile
		if rows.Scan(&id, &raw) != nil || json.Unmarshal([]byte(raw), &p) != nil || id != p.ID || !p.ValidConfirmed() {
			return nil, errUnsafeSnapshot
		}
		if p.OwnerID != owner {
			continue
		}
		if latest[id] != p {
			return nil, errUnsafeSnapshot
		}
		delete(latest, id)
		result = append(result, p)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(latest) != 0 {
		return nil, errUnsafeSnapshot
	}
	// Exit-only nodes legitimately have no local owner profiles. An empty
	// settled snapshot must still match the runtime inventory (ProfileCount=0).
	return result, nil
}
