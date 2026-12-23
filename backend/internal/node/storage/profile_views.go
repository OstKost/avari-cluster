package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

// ProfileView is the client-facing projection of a profile and its latest
// operation. Name/Route/UserID/ServerID come from optional session metadata.
type ProfileView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	OwnerID     string `json:"owner_id"`
	Protocol    string `json:"protocol"`
	Route       string `json:"route"`
	UserID      string `json:"user_id,omitempty"`
	ServerID    string `json:"server_id,omitempty"`
	Status      string `json:"status"`
	Version     uint64 `json:"version"`
	Revoked     bool   `json:"revoked,omitempty"`
	OperationID string `json:"operation_id,omitempty"`
}

func mapProfileStatus(p profiles.Profile, opStatus string) string {
	if p.Revoked {
		return "Revoked"
	}
	if p.Blocked {
		return "Blocked"
	}
	switch opStatus {
	case string(AcceptedLocally), string(Applying), "":
		return "Pending"
	case string(Applied):
		return "Applied"
	case string(Conflict):
		return "Conflict"
	case string(Rejected):
		return "Failed"
	default:
		return "Pending"
	}
}

func upsertProfileMetadata(ctx context.Context, conn *sql.Conn, cmd profiles.Command) error {
	if cmd.ProfileID == "" || (cmd.Name == "" && cmd.Route == "" && cmd.UserID == "" && cmd.ServerID == "") {
		return nil
	}
	_, err := conn.ExecContext(ctx, `INSERT INTO profile_metadata (profile_id, name, route, user_id, server_id)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(profile_id) DO UPDATE SET
			name = CASE WHEN excluded.name != '' THEN excluded.name ELSE profile_metadata.name END,
			route = CASE WHEN excluded.route != '' THEN excluded.route ELSE profile_metadata.route END,
			user_id = CASE WHEN excluded.user_id != '' THEN excluded.user_id ELSE profile_metadata.user_id END,
			server_id = CASE WHEN excluded.server_id != '' THEN excluded.server_id ELSE profile_metadata.server_id END`,
		cmd.ProfileID, cmd.Name, cmd.Route, cmd.UserID, cmd.ServerID)
	if err != nil {
		return fmt.Errorf("write profile metadata: %w", err)
	}
	return nil
}

func (s *Store) listProfileViews(ctx context.Context, where string, args ...any) ([]ProfileView, error) {
	query := `SELECT p.profile_id, p.profile_json,
		COALESCE((SELECT o.operation_id FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id ORDER BY o.rowid DESC LIMIT 1),''),
		COALESCE((SELECT o.status FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id ORDER BY o.rowid DESC LIMIT 1),''),
		COALESCE((SELECT o.command_json FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id ORDER BY o.rowid DESC LIMIT 1),''),
		COALESCE(m.name,''), COALESCE(m.route,''), COALESCE(m.user_id,''), COALESCE(m.server_id,'')
		FROM profiles p LEFT JOIN profile_metadata m ON m.profile_id = p.profile_id`
	if where != "" {
		query += " WHERE " + where
	}
	query += " ORDER BY p.profile_id"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProfileView
	for rows.Next() {
		var id, profileJSON, opID, opStatus, commandJSON string
		var metaName, metaRoute, metaUserID, metaServerID string
		if err := rows.Scan(&id, &profileJSON, &opID, &opStatus, &commandJSON, &metaName, &metaRoute, &metaUserID, &metaServerID); err != nil {
			return nil, err
		}
		var p profiles.Profile
		if err := json.Unmarshal([]byte(profileJSON), &p); err != nil {
			return nil, err
		}
		var cmd profiles.Command
		if commandJSON != "" {
			_ = json.Unmarshal([]byte(commandJSON), &cmd)
		}
		name := metaName
		if name == "" {
			name = cmd.Name
		}
		if name == "" {
			name = p.ID
		}
		route := metaRoute
		if route == "" {
			route = cmd.Route
		}
		if route == "" {
			route = "Direct"
		}
		userID := metaUserID
		if userID == "" {
			userID = cmd.UserID
		}
		serverID := metaServerID
		if serverID == "" {
			serverID = cmd.ServerID
		}
		out = append(out, ProfileView{ID: p.ID, Name: name, OwnerID: p.OwnerID, Protocol: p.Protocol, Route: route, UserID: userID, ServerID: serverID, Status: mapProfileStatus(p, opStatus), Version: p.Version, Revoked: p.Revoked, OperationID: opID})
	}
	return out, rows.Err()
}

func (s *Store) ListProfileViews(ctx context.Context) ([]ProfileView, error) {
	return s.listProfileViews(ctx, "")
}

func (s *Store) ListProfileViewsForUser(ctx context.Context, userID string) ([]ProfileView, error) {
	if userID == "" {
		return nil, profiles.ErrInvalid
	}
	views, err := s.listProfileViews(ctx, "(m.user_id = ? OR EXISTS(SELECT 1 FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id AND json_extract(o.command_json,'$.UserID')=?))", userID, userID)
	if err != nil {
		return nil, err
	}
	pending, err := s.listPendingCreateViewsForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(pending) == 0 {
		return views, nil
	}
	seen := make(map[string]bool, len(views))
	for _, view := range views {
		seen[view.ID] = true
	}
	for _, view := range pending {
		if !seen[view.ID] {
			views = append(views, view)
		}
	}
	sort.Slice(views, func(i, j int) bool { return views[i].ID < views[j].ID })
	return views, nil
}

// listPendingCreateViewsForUser projects accepted self-service create
// operations before the Owner has inserted a profiles row. Without this union
// a pending key exists in operations but is invisible in GET /self/profiles.
func (s *Store) listPendingCreateViewsForUser(ctx context.Context, userID string) ([]ProfileView, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.operation_id, o.command_json
		FROM operations o
		WHERE o.status IN (?, ?)
		  AND json_extract(o.command_json, '$.Kind') = ?
		  AND COALESCE(json_extract(o.command_json, '$.UserID'), '') = ?
		  AND NOT EXISTS (
			SELECT 1 FROM profiles p
			WHERE p.profile_id = json_extract(o.command_json, '$.ProfileID')
		  )
		ORDER BY json_extract(o.command_json, '$.ProfileID')`,
		string(AcceptedLocally), string(Applying), string(profiles.Create), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProfileView
	for rows.Next() {
		var operationID, commandJSON string
		if err := rows.Scan(&operationID, &commandJSON); err != nil {
			return nil, err
		}
		var cmd profiles.Command
		if err := json.Unmarshal([]byte(commandJSON), &cmd); err != nil {
			return nil, err
		}
		if cmd.ProfileID == "" {
			continue
		}
		name := cmd.Name
		if name == "" {
			name = cmd.ProfileID
		}
		route := cmd.Route
		if route == "" {
			route = "Direct"
		}
		out = append(out, ProfileView{
			ID:          cmd.ProfileID,
			Name:        name,
			OwnerID:     cmd.OwnerID,
			Protocol:    cmd.Protocol,
			Route:       route,
			UserID:      userID,
			ServerID:    cmd.ServerID,
			Status:      "Pending",
			Version:     0,
			OperationID: operationID,
		})
	}
	return out, rows.Err()
}

func (s *Store) ProfileView(ctx context.Context, id string) (ProfileView, error) {
	if id == "" {
		return ProfileView{}, profiles.ErrInvalid
	}
	views, err := s.listProfileViews(ctx, "p.profile_id=?", id)
	if err != nil {
		return ProfileView{}, err
	}
	if len(views) == 0 {
		return ProfileView{}, ErrNotFound
	}
	return views[0], nil
}

// ProfileUserID returns the optional owner-user metadata for session export.
func (s *Store) ProfileUserID(ctx context.Context, id string) (string, error) {
	if id == "" {
		return "", profiles.ErrInvalid
	}
	var userID string
	err := s.db.QueryRowContext(ctx, `SELECT user_id FROM profile_metadata WHERE profile_id = ?`, id).Scan(&userID)
	if err == nil {
		return userID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	var raw string
	err = s.db.QueryRowContext(ctx, `SELECT command_json FROM operations
		WHERE json_extract(command_json,'$.ProfileID')=? AND COALESCE(json_extract(command_json,'$.UserID'),'')!='' ORDER BY rowid DESC LIMIT 1`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var cmd profiles.Command
	if err := json.Unmarshal([]byte(raw), &cmd); err != nil {
		return "", nil
	}
	return cmd.UserID, nil
}
