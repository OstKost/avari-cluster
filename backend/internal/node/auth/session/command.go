package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
)

const CommandVersion = "avari-session-command-v1"

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

var validActions = map[string]struct{}{
	"create": {}, "revoke": {}, "block": {}, "unblock": {}, "rotate": {}, "export": {},
	"critical:create": {}, "critical:rotate": {}, "critical:export": {},
	"profile:read": {}, "profile:update": {},
	"node:read": {}, "node:write": {}, "cascade:read": {}, "cascade:write": {},
	"user:read": {}, "user:write": {}, "request:read": {}, "request:decide": {},
	"membership:read": {}, "membership:write": {}, "trust:read": {}, "trust:checkpoint": {},
	"grant:read": {}, "grant:issue": {}, "grant:revoke": {}, "role:assign": {},
	"audit:read": {}, "operation:read": {},
	"billing:read": {}, "billing:adjust": {}, "billing:review": {}, "billing:configure": {}, "limit:read": {}, "limit:write": {},
	"self:profile:read": {}, "self:profile:create": {}, "self:profile:export": {},
	"self:balance:read": {}, "self:billing:pay": {}, "self:billing:snooze": {},
	"self:limit:read": {}, "self:request:create": {}, "self:request:read": {},
}

// Command is the canonical avari-session-command-v1 payload for Web Admin,
// Web ЛК and TMA. It is authenticated by the Node session cookie and CSRF
// header; the authority grant is verified separately by Node and Owner.
type Command struct {
	V               string `json:"v"`
	Cluster         string `json:"cluster"`
	OperationID     string `json:"operation_id"`
	ActorID         string `json:"actor_id"`
	GrantID         string `json:"grant_id"`
	Action          string `json:"action"`
	OwnerID         string `json:"owner_id"`
	ProfileID       string `json:"profile_id"`
	ExpectedVersion uint64 `json:"expected_version"`
	PayloadSHA256   string `json:"payload_sha256"`
}

// Validate checks shape and allowed action. Authorization, trust freshness,
// version and grant scope are checked by the server and Owner independently.
func (c Command) Validate() error {
	if c.V != CommandVersion || c.Cluster == "" || len(c.Cluster) > 128 || !idPattern.MatchString(c.OperationID) ||
		!idPattern.MatchString(c.ActorID) || !idPattern.MatchString(c.GrantID) ||
		!idPattern.MatchString(c.OwnerID) || !idPattern.MatchString(c.ProfileID) {
		return ErrInvalid
	}
	if _, ok := validActions[c.Action]; !ok {
		return ErrInvalid
	}
	if len(c.PayloadSHA256) != sha256.Size*2 {
		return ErrInvalid
	}
	if _, err := hex.DecodeString(c.PayloadSHA256); err != nil {
		return ErrInvalid
	}
	for _, r := range c.PayloadSHA256 {
		if r >= 'A' && r <= 'F' {
			return ErrInvalid
		}
	}
	return nil
}

// Canonical returns deterministic JSON bytes for hashing/audit. Field order is
// fixed by the struct and only validated ASCII fields are accepted.
func (c Command) Canonical() ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(c)
}

// Digest returns SHA-256 over the canonical command representation.
func (c Command) Digest() ([32]byte, error) {
	raw, err := c.Canonical()
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(raw), nil
}

// ValidAction reports whether action is in the canonical first-release/v0.8
// grant action set.
func ValidAction(action string) bool {
	_, ok := validActions[action]
	return ok
}

// IsCritical reports whether an action requires fresh trust, explicit UI
// confirmation and audit. Existing critical:* actions and the cluster-wide
// administrative actions are included.
func IsCritical(action string) bool {
	switch action {
	case "critical:create", "critical:rotate", "critical:export",
		"block", "unblock", "node:write", "cascade:write", "request:decide",
		"membership:write", "trust:checkpoint", "grant:issue", "grant:revoke",
		"role:assign", "billing:adjust", "billing:review", "billing:configure", "limit:write":
		return true
	}
	return false
}

// ErrUnsupportedAction is reserved for callers that distinguish an unknown
// action from a malformed command.
var ErrUnsupportedAction = errors.New("unsupported grant action")
