package admin

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	jose "github.com/go-jose/go-jose/v4"
)

const (
	MembershipEventType = "avari-membership-record-v1"
	NodeEventType       = "avari-node-record-v1"
	GrantEventType      = "avari-grant-event-v1"
	CheckpointType      = trust.CheckpointType

	maxEventLifetime = 24 * time.Hour
	clockSkew        = time.Minute
)

var (
	idPattern      = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	subjectPattern = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,128}$`)
	domainPattern  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?$`)
)

// MembershipEvent is an authority-signed membership record. It binds the
// admitted operation, requesting admin and exact membership change.
type MembershipEvent struct {
	Typ         string `json:"typ"`
	Cluster     string `json:"cluster"`
	OperationID string `json:"operation_id"`
	ActorID     string `json:"actor_id"`
	Subject     string `json:"subject"`
	NodeID      string `json:"node_id,omitempty"`
	Version     uint64 `json:"version"`
	Role        string `json:"role"`
	Status      string `json:"status"`
	Note        string `json:"note,omitempty"`
	ExpiresAt   int64  `json:"expires_at,omitempty"`
	IssuedAt    int64  `json:"issued_at"`
	Expires     int64  `json:"expires"`
}

// NodeEvent is an authority-signed registry metadata record for a node.
type NodeEvent struct {
	Typ         string   `json:"typ"`
	Cluster     string   `json:"cluster"`
	OperationID string   `json:"operation_id"`
	ActorID     string   `json:"actor_id"`
	NodeID      string   `json:"node_id"`
	Version     uint64   `json:"version"`
	Role        string   `json:"role"`
	Address     string   `json:"address"`
	Access      string   `json:"access"`
	Protocols   []string `json:"protocols"`
	IssuedAt    int64    `json:"issued_at"`
	Expires     int64    `json:"expires"`
}

type CheckpointToken struct {
	Cluster   string
	NodeID    string
	Challenge string
	Issued    int64
	Expires   int64
	Count     int64
	Digest    []byte
}

type GrantEventInfo struct {
	GrantID    string
	Version    uint64
	Action     string
	GrantToken string
	Grant      trust.GrantV3
}

func signJWS(key ed25519.PrivateKey, typ string, payload any) (string, error) {
	if len(key) != ed25519.PrivateKeySize || typ == "" || payload == nil {
		return "", ErrInvalid
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(raw)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

func verifyJWS(compact, typ string, key ed25519.PublicKey) ([]byte, error) {
	if len(compact) == 0 || len(compact) > 65536 || len(key) != ed25519.PublicKeySize || typ == "" {
		return nil, trust.ErrUnauthorized
	}
	signed, err := jose.ParseSignedCompact(compact, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(signed.Signatures) != 1 {
		return nil, trust.ErrUnauthorized
	}
	header := signed.Signatures[0].Protected
	if header.ExtraHeaders[jose.HeaderType] != typ || header.KeyID != "" || header.JSONWebKey != nil || header.Nonce != "" || len(header.ExtraHeaders) != 1 {
		return nil, trust.ErrUnauthorized
	}
	raw, err := signed.Verify(key)
	if err != nil {
		return nil, trust.ErrUnauthorized
	}
	return raw, nil
}

func headerTypeWithoutVerify(compact string) string {
	signed, err := jose.ParseSignedCompact(compact, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(signed.Signatures) != 1 {
		return ""
	}
	v, _ := signed.Signatures[0].Protected.ExtraHeaders[jose.HeaderType].(string)
	return v
}

// SignMembershipEvent is used by authority tooling and tests only. The private
// key must never be loaded by the Node process.
func SignMembershipEvent(key ed25519.PrivateKey, ev MembershipEvent) (string, error) {
	ev.Typ = MembershipEventType
	if len(key) != ed25519.PrivateKeySize {
		return "", ErrInvalid
	}
	return signJWS(key, MembershipEventType, ev)
}

func SignNodeEvent(key ed25519.PrivateKey, ev NodeEvent) (string, error) {
	ev.Typ = NodeEventType
	if len(key) != ed25519.PrivateKeySize {
		return "", ErrInvalid
	}
	return signJWS(key, NodeEventType, ev)
}

func ValidateMembershipEventShape(ev MembershipEvent, cluster string) error {
	if ev.Typ != MembershipEventType || ev.Cluster != cluster || !idPattern.MatchString(ev.OperationID) ||
		!idPattern.MatchString(ev.ActorID) || !subjectPattern.MatchString(ev.Subject) {
		return ErrInvalid
	}
	if !validMembershipRole(ev.Subject, ev.NodeID, ev.Role) || !validMembershipStatus(ev.Status) || ev.Version == 0 {
		return ErrInvalid
	}
	if ev.NodeID != "" && (!idPattern.MatchString(ev.NodeID) || ev.NodeID != ev.Subject) {
		return ErrInvalid
	}
	if ev.Note != "" && (len(ev.Note) > 256 || strings.ContainsAny(ev.Note, "\x00\r\n")) {
		return ErrInvalid
	}
	if ev.ExpiresAt < 0 || ev.IssuedAt <= 0 || ev.Expires <= ev.IssuedAt || ev.Expires-ev.IssuedAt > int64(maxEventLifetime/time.Second) {
		return ErrInvalid
	}
	return nil
}

func (s *Store) VerifyMembershipEvent(token string, now time.Time) (MembershipEvent, error) {
	var ev MembershipEvent
	raw, err := verifyJWS(token, MembershipEventType, s.root)
	if err != nil {
		return ev, trust.ErrUnauthorized
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&ev) != nil || dec.Decode(new(any)) == nil {
		return MembershipEvent{}, ErrInvalid
	}
	if err := ValidateMembershipEventShape(ev, s.cluster); err != nil {
		return ev, err
	}
	nowUnix := now.Unix()
	if nowUnix < ev.IssuedAt-int64(clockSkew/time.Second) || nowUnix >= ev.Expires {
		return MembershipEvent{}, trust.ErrUnauthorized
	}
	return ev, nil
}

// ValidateNodeEventShape verifies fields independent of time.
func ValidateNodeEventShape(ev NodeEvent, cluster string) error {
	if ev.Typ != NodeEventType || ev.Cluster != cluster || !idPattern.MatchString(ev.OperationID) ||
		!idPattern.MatchString(ev.ActorID) || !idPattern.MatchString(ev.NodeID) || ev.Version == 0 {
		return ErrInvalid
	}
	if !ValidNodeRole(ev.Role) || !ValidNodeAccess(ev.Access) || !ValidNodeAddress(ev.Address) || !ValidProtocols(ev.Protocols) {
		return ErrInvalid
	}
	if ev.IssuedAt <= 0 || ev.Expires <= ev.IssuedAt || ev.Expires-ev.IssuedAt > int64(maxEventLifetime/time.Second) {
		return ErrInvalid
	}
	return nil
}

func (s *Store) VerifyNodeEvent(token string, now time.Time) (NodeEvent, error) {
	var ev NodeEvent
	raw, err := verifyJWS(token, NodeEventType, s.root)
	if err != nil {
		return ev, trust.ErrUnauthorized
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&ev) != nil || dec.Decode(new(any)) == nil {
		return NodeEvent{}, ErrInvalid
	}
	if err := ValidateNodeEventShape(ev, s.cluster); err != nil {
		return ev, err
	}
	nowUnix := now.Unix()
	if nowUnix < ev.IssuedAt-int64(clockSkew/time.Second) || nowUnix >= ev.Expires {
		return NodeEvent{}, trust.ErrUnauthorized
	}
	return ev, nil
}

func array(data []byte, length int) ([]json.RawMessage, bool) {
	var values []json.RawMessage
	if json.Unmarshal(data, &values) != nil || len(values) != length {
		return nil, false
	}
	return values, true
}

func decodeJSON(data json.RawMessage, out any) bool {
	return string(data) != "null" && json.Unmarshal(data, out) == nil
}

func (s *Store) VerifyCheckpointToken(token string) (CheckpointToken, error) {
	var out CheckpointToken
	raw, err := verifyJWS(token, CheckpointType, s.root)
	if err != nil {
		return out, trust.ErrUnauthorized
	}
	a, ok := array(raw, 8)
	if !ok {
		return out, ErrInvalid
	}
	var typ, cluster, nodeID, challenge string
	var issued, expires, count int64
	var digest []byte
	if !decodeJSON(a[0], &typ) || !decodeJSON(a[1], &cluster) || !decodeJSON(a[2], &nodeID) || !decodeJSON(a[3], &challenge) ||
		!decodeJSON(a[4], &issued) || !decodeJSON(a[5], &expires) || !decodeJSON(a[6], &count) || !decodeJSON(a[7], &digest) {
		return out, ErrInvalid
	}
	nonce, err := base64.RawURLEncoding.DecodeString(challenge)
	if typ != CheckpointType || cluster != s.cluster || nodeID != s.nodeID || err != nil || len(nonce) != 32 ||
		base64.RawURLEncoding.EncodeToString(nonce) != challenge || issued <= 0 || expires <= issued || count < 1 || len(digest) != 32 {
		return out, ErrInvalid
	}
	out = CheckpointToken{Cluster: cluster, NodeID: nodeID, Challenge: challenge, Issued: issued, Expires: expires, Count: count, Digest: digest}
	return out, nil
}

// ParseGrantEvent verifies the authority signature and binding of an
// avari-grant-event-v1 carrying an avari-grant-v3 token.
func (s *Store) ParseGrantEvent(event string) (GrantEventInfo, error) {
	raw, err := verifyJWS(event, GrantEventType, s.root)
	if err != nil {
		return GrantEventInfo{}, trust.ErrUnauthorized
	}
	a, ok := array(raw, 6)
	if !ok {
		return GrantEventInfo{}, ErrInvalid
	}
	var typ, cluster, grantID, action, grantToken string
	var version uint64
	if !decodeJSON(a[0], &typ) || !decodeJSON(a[1], &cluster) || !decodeJSON(a[2], &grantID) ||
		!decodeJSON(a[3], &version) || !decodeJSON(a[4], &action) || !decodeJSON(a[5], &grantToken) {
		return GrantEventInfo{}, ErrInvalid
	}
	if typ != GrantEventType || cluster != s.cluster || !idPattern.MatchString(grantID) ||
		!((action == "issue" && version == 1) || (action == "revoke" && version == 2)) {
		return GrantEventInfo{}, ErrInvalid
	}
	g, err := trust.ParseGrantV3(grantToken, s.root, s.cluster)
	if err != nil || g.GrantID != grantID {
		return GrantEventInfo{}, trust.ErrUnauthorized
	}
	return GrantEventInfo{GrantID: grantID, Version: version, Action: action, GrantToken: grantToken, Grant: g}, nil
}

// ValidID validates an opaque identifier used by admin commands.
func ValidID(id string) bool { return idPattern.MatchString(id) }

func ValidSubject(subject string) bool { return subjectPattern.MatchString(subject) }

func validMembershipStatus(status string) bool {
	switch status {
	case "Active", "Pending", "Revoked", "Expired":
		return true
	}
	return false
}

func validMembershipRole(subject, nodeID, role string) bool {
	switch role {
	case "web-admin", "desktop-admin", "user", "operator":
		return nodeID == ""
	case "node", "Entry", "Exit", "Owner":
		return nodeID != "" || role == "node" || role == "Entry" || role == "Exit" || role == "Owner"
	}
	return false
}

func ValidNodeRole(role string) bool {
	switch role {
	case "Entry", "Exit", "Owner":
		return true
	}
	return false
}

func ValidNodeAccess(access string) bool {
	switch access {
	case "public", "exclusive", "admin":
		return true
	}
	return false
}

var nodeProtocols = map[string]string{
	"amneziawg":       "AmneziaWG",
	"awg":             "AmneziaWG",
	"hysteria 2":      "Hysteria 2",
	"hysteria2":       "Hysteria 2",
	"hy2":             "Hysteria 2",
	"mieru":           "Mieru",
	"vless + reality": "VLESS + REALITY",
	"vless+reality":   "VLESS + REALITY",
	"vless":           "VLESS + REALITY",
}

func NormalizeProtocol(protocol string) (string, bool) {
	v, ok := nodeProtocols[strings.ToLower(strings.TrimSpace(protocol))]
	return v, ok
}

func ValidProtocols(protocols []string) bool {
	if len(protocols) == 0 || len(protocols) > 8 {
		return false
	}
	seen := map[string]bool{}
	for _, p := range protocols {
		if p != strings.TrimSpace(p) {
			return false
		}
		norm, ok := NormalizeProtocol(p)
		if !ok || seen[norm] {
			return false
		}
		seen[norm] = true
	}
	return true
}

// ValidNodeAddress accepts a bare hostname/IP or host:port without scheme,
// path, userinfo, zone or control characters.
func ValidNodeAddress(address string) bool {
	if address == "" || len(address) > 255 || address != strings.TrimSpace(address) ||
		strings.ContainsAny(address, "/\\?#@ \t\r\n\x00[]") {
		return false
	}
	host := address
	if strings.Count(address, ":") == 1 {
		parts := strings.SplitN(address, ":", 2)
		host = parts[0]
		if parts[1] == "" || len(parts[1]) > 5 {
			return false
		}
		port := 0
		for _, r := range parts[1] {
			if r < '0' || r > '9' {
				return false
			}
			port = port*10 + int(r-'0')
		}
		if port < 1 || port > 65535 {
			return false
		}
	} else if strings.Contains(address, ":") {
		return false
	}
	if host == "" || len(host) > 253 || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return false
	}
	if parseIP(host) {
		return true
	}
	host = strings.ToLower(host)
	if host == "localhost" {
		return true
	}
	return domainPattern.MatchString(host) && strings.Contains(host, ".")
}

func parseIP(host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" || addr.Is4In6() {
		return false
	}
	return true
}

func normalizeProtocols(in []string) []string {
	out := make([]string, 0, len(in))
	for _, p := range in {
		norm, _ := NormalizeProtocol(p)
		out = append(out, norm)
	}
	return out
}

func uniqueID(prefix, operationID string) string {
	candidate := prefix + operationID
	if len(candidate) <= 128 && idPattern.MatchString(candidate) {
		return candidate
	}
	// Deterministic compact fallback derived from the operation ID.
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	hash := fnv64(operationID)
	var b strings.Builder
	b.WriteString(prefix)
	for i := 0; i < 16; i++ {
		b.WriteByte(alphabet[hash%uint64(len(alphabet))])
		hash /= uint64(len(alphabet))
	}
	return b.String()
}

func fnv64(s string) uint64 {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}

var _ = errors.Is
