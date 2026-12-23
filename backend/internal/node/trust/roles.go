package trust

import "crypto/ed25519"

// Only the authority chooses the role. No request header or client assertion
// can extend this action list. Read/export scopes are separate from mutations.
func permits(role, action string) bool {
	switch role {
	case "admin":
		return GrantRoleAllows(role, action)
	case "web-admin":
		switch action {
		case "create", "revoke", "block", "unblock":
			return true
		}
		return false
	case "desktop-admin":
		switch action {
		case "create", "revoke", "block", "unblock", "critical:create", "critical:rotate", "critical:export":
			return true
		}
		return false
	default:
		return false
	}
}

type grantClaims struct {
	cluster, id, owner, profile, action, role string
	subject                                   ed25519.PublicKey
	start, end                                int64
}

// The historical format may be ingested for replication and revocation only.
func parseGrant(token string, root ed25519.PublicKey, history bool) (grantClaims, error) {
	var g grantClaims
	if len(root) != ed25519.PublicKeySize || len(token) == 0 || len(token) > 65536 {
		return g, ErrUnauthorized
	}
	typ := "avari-grant-v2"
	data, err := verifyJWS(token, typ, root)
	size := 10
	if err != nil && history {
		typ = "avari-grant-v1"
		size = 9
		data, err = verifyJWS(token, typ, root)
	}
	if err != nil {
		return g, ErrUnauthorized
	}
	a, ok := array(data, size)
	var payloadType string
	if !ok || !decode(a[0], &payloadType) || payloadType != typ ||
		!decode(a[1], &g.cluster) || !decode(a[2], &g.id) || !decode(a[3], &g.subject) ||
		!decode(a[4], &g.owner) || !decode(a[5], &g.profile) || !decode(a[6], &g.action) ||
		!decode(a[7], &g.start) || !decode(a[8], &g.end) {
		return g, ErrUnauthorized
	}
	if g.cluster == "" || g.id == "" || g.owner == "" || g.profile == "" || len(g.subject) != ed25519.PublicKeySize || g.start <= 0 || g.end <= g.start {
		return g, ErrUnauthorized
	}
	if size == 10 {
		if !decode(a[9], &g.role) || !permits(g.role, g.action) {
			return g, ErrUnauthorized
		}
	} else if g.action != "create" && g.action != "revoke" && g.action != "critical:create" {
		return g, ErrUnauthorized
	}
	return g, nil
}
