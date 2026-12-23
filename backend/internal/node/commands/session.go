package commands

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/OstKost/avari-cluster/backend/internal/node/actions"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/protocols"
)

// ProfilePayload is the strict payload shape accepted for profile-command
// session actions. The fields used depend on the action.
type ProfilePayload struct {
	Protocol  string `json:"protocol"`
	Name      string `json:"name"`
	Route     string `json:"route"`
	OwnerID   string `json:"owner_id"`
	UserID    string `json:"user_id"`
	ProfileID string `json:"profile_id"`
	ServerID  string `json:"server_id"`
	Access    string `json:"access"`
}

// ValidationError carries a client-facing payload reason while matching
// profiles.ErrInvalid for callers that map error classes.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }
func (e *ValidationError) Unwrap() error { return profiles.ErrInvalid }

func invalidPayload(msg string) error { return &ValidationError{Msg: msg} }

// BuildProfileCommand is the single action+payload -> profiles.Command mapping
// shared by the HTTP command endpoint and trust verification. It validates
// the payload exactly as the command boundary requires and never accepts
// unknown fields.
func BuildProfileCommand(action string, payload []byte, base profiles.Command, actorID string) (profiles.Command, error) {
	kind, self, ok := actions.ProfileKind(action)
	if !ok {
		return profiles.Command{}, invalidPayload("unsupported session action")
	}
	cmd := base
	cmd.Kind = profiles.Kind(kind)
	switch kind {
	case string(profiles.Create):
		var p ProfilePayload
		if !decodeStrict(payload, &p) || p.Protocol == "" {
			return profiles.Command{}, invalidPayload("invalid create payload")
		}
		canonical, ok := protocols.Canonical(p.Protocol)
		if !ok {
			return profiles.Command{}, invalidPayload("unsupported profile protocol")
		}
		cmd.Protocol = canonical
		cmd.Name = p.Name
		cmd.Route = p.Route
		cmd.UserID = p.UserID
		cmd.ServerID = p.ServerID
		if cmd.ProfileID == "-" {
			if p.ProfileID == "" {
				return profiles.Command{}, invalidPayload("profile_id required")
			}
			cmd.ProfileID = p.ProfileID
		}
		if self {
			cmd.UserID = actorID
		}
	case string(profiles.Block), string(profiles.Unblock):
		var p ProfilePayload
		wantAccess := "blocked"
		if cmd.Kind == profiles.Unblock {
			wantAccess = "active"
		}
		if !decodeStrict(payload, &p) || p.Access != wantAccess || p.ProfileID != "" && p.ProfileID != cmd.ProfileID {
			return profiles.Command{}, invalidPayload("invalid block/unblock payload")
		}
	case string(profiles.Revoke), string(profiles.Rotate), "export":
		// No action-specific payload fields.
	}
	return cmd, nil
}

func decodeStrict(raw []byte, dst any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && dec.Decode(new(any)) == io.EOF
}
