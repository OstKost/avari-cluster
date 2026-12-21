package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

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

func (s *Store) listProfileViews(ctx context.Context, where string, args ...any) ([]ProfileView, error) {
	query := `SELECT p.profile_id, p.profile_json,
		COALESCE((SELECT o.operation_id FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id ORDER BY o.rowid DESC LIMIT 1),''),
		COALESCE((SELECT o.status FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id ORDER BY o.rowid DESC LIMIT 1),''),
		COALESCE((SELECT o.command_json FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id ORDER BY o.rowid DESC LIMIT 1),'')
		FROM profiles p`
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
		if err := rows.Scan(&id, &profileJSON, &opID, &opStatus, &commandJSON); err != nil {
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
		name := cmd.Name
		if name == "" {
			name = p.ID
		}
		route := cmd.Route
		if route == "" {
			route = "Direct"
		}
		out = append(out, ProfileView{ID: p.ID, Name: name, OwnerID: p.OwnerID, Protocol: p.Protocol, Route: route, UserID: cmd.UserID, ServerID: cmd.ServerID, Status: mapProfileStatus(p, opStatus), Version: p.Version, Revoked: p.Revoked, OperationID: opID})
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
	return s.listProfileViews(ctx, "EXISTS(SELECT 1 FROM operations o WHERE json_extract(o.command_json,'$.ProfileID')=p.profile_id AND json_extract(o.command_json,'$.UserID')=?)", userID)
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
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT command_json FROM operations
		WHERE json_extract(command_json,'$.ProfileID')=? ORDER BY rowid DESC LIMIT 1`, id).Scan(&raw)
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
