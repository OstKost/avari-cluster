package trust

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

const GrantV3Type = "avari-grant-v3"

// GrantV3 is the authority-signed session actor grant for Web Admin, Web ЛК
// and TMA. Wire format: compact JWS EdDSA with header typ avari-grant-v3 and
// the JSON object below as payload.
type GrantV3 struct {
	Typ       string `json:"typ"`
	Cluster   string `json:"cluster"`
	GrantID   string `json:"grant_id"`
	ActorID   string `json:"actor_id"`
	OwnerID   string `json:"owner_id"`
	ProfileID string `json:"profile_id"`
	Action    string `json:"action"`
	Role      string `json:"role"`
	NotBefore int64  `json:"not_before"`
	NotAfter  int64  `json:"not_after"`
}

// SessionCommand is the canonical avari-session-command-v1 request bound to
// the authenticated Node session and the authority-signed grant.
type SessionCommand struct {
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

var grantIdentifier = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

var validGrantActions = map[string]struct{}{
	"create": {}, "revoke": {}, "block": {}, "unblock": {}, "rotate": {}, "export": {},
	"critical:create": {}, "critical:rotate": {}, "critical:export": {}, "critical:revoke": {},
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

// IsCriticalGrantAction reports whether the action requires a fresh trust
// checkpoint, explicit UI confirmation and audit.
func IsCriticalGrantAction(action string) bool {
	switch action {
	case "critical:create", "critical:rotate", "critical:export", "critical:revoke",
		"block", "unblock", "node:write", "cascade:write", "request:decide",
		"membership:write", "trust:checkpoint", "grant:issue", "grant:revoke",
		"role:assign", "billing:adjust", "billing:review", "billing:configure", "limit:write":
		return true
	}
	return false
}

func ValidGrantAction(action string) bool {
	_, ok := validGrantActions[action]
	return ok
}

// GrantRoleAllows reports whether an authority-assigned role may hold action.
func GrantRoleAllows(role, action string) bool {
	if _, ok := validGrantActions[action]; !ok {
		return false
	}
	switch role {
	case "web-admin", "desktop-admin":
		return !isUserOnlyAction(action)
	case "user":
		switch action {
		case "self:profile:read", "self:profile:create", "self:profile:export",
			"self:balance:read", "self:billing:pay", "self:billing:snooze",
			"self:limit:read", "self:request:create", "self:request:read":
			return true
		}
		return false
	default:
		return false
	}
}

func validGrantV3(g GrantV3) bool {
	if g.Typ != GrantV3Type || g.Cluster == "" || len(g.Cluster) > 128 ||
		!grantIdentifier.MatchString(g.GrantID) || !grantIdentifier.MatchString(g.ActorID) {
		return false
	}
	if g.OwnerID != "" && g.OwnerID != "*" && !grantIdentifier.MatchString(g.OwnerID) {
		return false
	}
	if g.ProfileID != "" && g.ProfileID != "*" && !grantIdentifier.MatchString(g.ProfileID) {
		return false
	}
	if !ValidGrantAction(g.Action) {
		return false
	}
	if g.NotBefore <= 0 || g.NotAfter <= g.NotBefore {
		return false
	}
	return GrantRoleAllows(g.Role, g.Action)
}

func isUserOnlyAction(action string) bool {
	switch action {
	case "self:profile:read", "self:profile:create", "self:profile:export",
		"self:balance:read", "self:billing:pay", "self:billing:snooze",
		"self:limit:read", "self:request:create", "self:request:read":
		return true
	}
	return false
}

// SignGrantV3 creates a compact JWS EdDSA authority grant. It is used by the
// offline membership CLI and synthetic tests.
func SignGrantV3(key ed25519.PrivateKey, g GrantV3) (string, error) {
	if len(key) != ed25519.PrivateKeySize || !validGrantV3(g) {
		return "", ErrUnauthorized
	}
	payload, err := json.Marshal(g)
	if err != nil {
		return "", err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(GrantV3Type)))
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

// GrantEventType is the authority-signed grant event envelope type used by
// the trust registry to issue or revoke a grant.
const GrantEventType = "avari-grant-event-v1"

// SignGrantEvent creates a compact JWS authority event for an issued or
// revoked grant. Version 1 is issue, version 2 is revoke.
func SignGrantEvent(key ed25519.PrivateKey, cluster, grantID string, version uint64, action, grant string) (string, error) {
	if len(key) != ed25519.PrivateKeySize || cluster == "" || len(cluster) > 128 || !grantIdentifier.MatchString(grantID) || grant == "" || len(grant) > 65536 {
		return "", ErrUnauthorized
	}
	if !((action == "issue" && version == 1) || (action == "revoke" && version == 2)) {
		return "", ErrUnauthorized
	}
	payload, err := json.Marshal([]any{GrantEventType, cluster, grantID, version, action, grant})
	if err != nil {
		return "", err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(GrantEventType)))
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

// ParseGrantV3 verifies the authority signature, type header, cluster and
// claim shape. Revocation and freshness are checked against the registry by
// VerifySessionCommand or the HTTP handler.
func ParseGrantV3(token string, root ed25519.PublicKey, cluster string) (GrantV3, error) {
	var g GrantV3
	if len(root) != ed25519.PublicKeySize || cluster == "" || token == "" || len(token) > 65536 {
		return g, ErrUnauthorized
	}
	raw, err := verifyJWS(token, GrantV3Type, root)
	if err != nil {
		return g, ErrUnauthorized
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&g) != nil || dec.Decode(new(any)) == nil {
		return GrantV3{}, ErrUnauthorized
	}
	if !validGrantV3(g) || g.Cluster != cluster {
		return GrantV3{}, ErrUnauthorized
	}
	return g, nil
}

func validSessionCommand(c SessionCommand) bool {
	if c.V != "avari-session-command-v1" || c.Cluster == "" || len(c.Cluster) > 128 ||
		!grantIdentifier.MatchString(c.OperationID) || !grantIdentifier.MatchString(c.ActorID) ||
		!grantIdentifier.MatchString(c.GrantID) || !grantIdentifier.MatchString(c.OwnerID) ||
		!grantIdentifier.MatchString(c.ProfileID) {
		return false
	}
	if _, ok := validGrantActions[c.Action]; !ok {
		return false
	}
	if len(c.PayloadSHA256) != sha256.Size*2 {
		return false
	}
	if _, err := hex.DecodeString(c.PayloadSHA256); err != nil {
		return false
	}
	return c.PayloadSHA256 == string(bytes.ToLower([]byte(c.PayloadSHA256)))
}

// VerifySessionCommand independently checks the authority grant, role/action
// scope, expiry, revocation and freshness (for critical actions) and that the
// command is bound to the exact grant and cluster.
func VerifySessionCommand(ctx context.Context, registry Registry, root ed25519.PublicKey, cluster, grantToken string, c SessionCommand, now time.Time) (GrantV3, error) {
	var zero GrantV3
	if registry == nil || !validSessionCommand(c) || c.Cluster != cluster {
		return zero, ErrUnauthorized
	}
	g, err := ParseGrantV3(grantToken, root, cluster)
	if err != nil {
		return zero, err
	}
	if g.GrantID != c.GrantID || g.ActorID != c.ActorID || g.Action != c.Action {
		return zero, ErrUnauthorized
	}
	if g.OwnerID != "" && g.OwnerID != "*" && g.OwnerID != c.OwnerID {
		return zero, ErrUnauthorized
	}
	if g.ProfileID != "" && g.ProfileID != "*" && g.ProfileID != c.ProfileID {
		return zero, ErrUnauthorized
	}
	if now.Unix() < g.NotBefore || now.Unix() >= g.NotAfter {
		return zero, ErrUnauthorized
	}
	if critical := IsCriticalGrantAction(c.Action); critical {
		guard, ok := registry.(interface {
			CheckCritical(context.Context, string, string, string) error
		})
		if !ok {
			return zero, ErrUnauthorized
		}
		if err := guard.CheckCritical(ctx, cluster, g.GrantID, grantToken); err != nil {
			return zero, err
		}
	} else {
		active, err := registry.GrantActive(ctx, cluster, g.GrantID, grantToken)
		if err != nil {
			return zero, err
		}
		if !active {
			return zero, ErrUnauthorized
		}
	}
	return g, nil
}

var ErrSessionCommandReplay = errors.New("session command replay")

// GrantV3Record is a verified session grant with its compact JWS token for
// client session/grant listing. It never contains secrets beyond the grant.
type GrantV3Record struct {
	GrantID   string `json:"grant_id"`
	Token     string `json:"token"`
	Action    string `json:"action"`
	Role      string `json:"role"`
	OwnerID   string `json:"owner_id,omitempty"`
	ProfileID string `json:"profile_id,omitempty"`
	NotBefore int64  `json:"not_before"`
	NotAfter  int64  `json:"not_after"`
	Revoked   bool   `json:"revoked,omitempty"`
}

// ListGrantV3 returns verified avari-grant-v3 records, optionally filtered by
// actor and role. Legacy v1/v2/catalog grants are ignored.
func (r *SignedRegistry) ListGrantV3(ctx context.Context, actorID, role string) ([]GrantV3Record, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT grant_id, grant_jws, revoked FROM grants ORDER BY grant_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GrantV3Record
	for rows.Next() {
		var id, token string
		var revoked int
		if err := rows.Scan(&id, &token, &revoked); err != nil {
			return nil, err
		}
		g, err := ParseGrantV3(token, r.root, r.cluster)
		if err != nil {
			continue
		}
		if actorID != "" && g.ActorID != actorID {
			continue
		}
		if role != "" && g.Role != role {
			continue
		}
		ownerID, profileID := g.OwnerID, g.ProfileID
		if ownerID == "*" {
			ownerID = ""
		}
		if profileID == "*" {
			profileID = ""
		}
		out = append(out, GrantV3Record{GrantID: g.GrantID, Token: token, Action: g.Action, Role: g.Role, OwnerID: ownerID, ProfileID: profileID, NotBefore: g.NotBefore, NotAfter: g.NotAfter, Revoked: revoked != 0})
	}
	return out, rows.Err()
}

// NodeRecord is a non-secret membership projection for session read APIs.
type NodeRecord struct {
	NodeID         string `json:"node_id,omitempty"`
	ActorID        string `json:"actor_id,omitempty"`
	Subject        string `json:"subject"`
	Role           string `json:"role,omitempty"`
	Status         string `json:"status"`
	KeyFingerprint string `json:"key_fingerprint,omitempty"`
}

func (r *SignedRegistry) ListNodes(ctx context.Context) ([]NodeRecord, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT node_id, tls_spki, revoked FROM nodes ORDER BY node_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NodeRecord
	for rows.Next() {
		var id string
		var spki []byte
		var revoked int
		if err := rows.Scan(&id, &spki, &revoked); err != nil {
			return nil, err
		}
		status := "Active"
		if revoked != 0 {
			status = "Revoked"
		}
		fingerprint := ""
		if len(spki) > 0 {
			sum := sha256.Sum256(spki)
			fingerprint = "SHA256:" + hex.EncodeToString(sum[:])
		}
		out = append(out, NodeRecord{NodeID: id, Subject: id, Role: "node", Status: status, KeyFingerprint: fingerprint})
	}
	return out, rows.Err()
}

// HasActiveGrant reports whether actorID currently holds a non-revoked,
// unexpired avari-grant-v3 for action. It is used by session read routes.
func (r *SignedRegistry) HasActiveGrant(ctx context.Context, actorID, action string, now time.Time) (bool, error) {
	return r.HasActiveGrantForRole(ctx, actorID, "", action, now)
}

// HasActiveGrantForRole additionally requires the grant role to match the
// current session role. After a role change old role grants are no longer
// usable, preventing escalation/retention across demotion or promotion.
func (r *SignedRegistry) HasActiveGrantForRole(ctx context.Context, actorID, role, action string, now time.Time) (bool, error) {
	if actorID == "" || action == "" {
		return false, nil
	}
	rows, err := r.db.QueryContext(ctx, "SELECT grant_jws FROM grants WHERE revoked=0 ORDER BY grant_id")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			return false, err
		}
		g, err := ParseGrantV3(token, r.root, r.cluster)
		if err != nil {
			continue
		}
		if role != "" && g.Role != role {
			continue
		}
		if g.ActorID == actorID && g.Action == action && now.Unix() >= g.NotBefore && now.Unix() < g.NotAfter {
			return true, nil
		}
	}
	return false, rows.Err()
}
