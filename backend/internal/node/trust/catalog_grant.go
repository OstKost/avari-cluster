package trust

import (
	"context"
	"crypto/ed25519"
	"database/sql"

	"github.com/google/uuid"
)

const CatalogGrantType = "avari-catalog-grant-v1"

type catalogGrant struct {
	grantClaims
	epoch int64
	user  string
}

// Separate signature domain. Profile verification never parses this grant.
func parseCatalogGrant(token string, root ed25519.PublicKey) (catalogGrant, error) {
	var g catalogGrant
	if len(root) != ed25519.PublicKeySize || len(token) > 65536 {
		return g, ErrUnauthorized
	}
	raw, err := verifyJWS(token, CatalogGrantType, root)
	if err != nil {
		return g, ErrUnauthorized
	}
	fields, ok := array(raw, 11)
	var typ string
	if !ok || !decode(fields[0], &typ) || typ != CatalogGrantType || !decode(fields[1], &g.cluster) || !decode(fields[2], &g.id) || !decode(fields[3], &g.subject) || !decode(fields[4], &g.owner) || !decode(fields[5], &g.epoch) || !decode(fields[6], &g.user) || !decode(fields[7], &g.action) || !decode(fields[8], &g.start) || !decode(fields[9], &g.end) || !decode(fields[10], &g.role) {
		return catalogGrant{}, ErrUnauthorized
	}
	if g.cluster == "" || g.id == "" || g.owner == "" || g.epoch < 1 || len(g.subject) != ed25519.PublicKeySize || g.start <= 0 || g.end <= g.start || !ValidCatalogScope(g.role, g.action, g.user) {
		return catalogGrant{}, ErrUnauthorized
	}
	return g, nil
}

// ValidCatalogScope is shared by the offline signer and receiving registries.
func ValidCatalogScope(role, action, user string) bool {
	if role != "desktop-admin" && role != "web-admin" {
		return false
	}
	switch action {
	case "list", "create":
		return user == ""
	case "get", "rename", "delete":
		id, err := uuid.Parse(user)
		return err == nil && id.String() == user
	default:
		return false
	}
}

// Issuance shares the assignment transaction lock. Replicas may receive
// events out of order and must recheck the epoch before using the grant.
func (r *SignedRegistry) checkCatalogIssuer(ctx context.Context, conn *sql.Conn, g catalogGrant) error {
	var token string
	err := conn.QueryRowContext(ctx, `SELECT token FROM issuer_catalog c
 JOIN membership_issuer i ON c.epoch=i.catalog_head
 JOIN nodes n ON n.node_id=? AND n.revoked=0
 WHERE c.epoch=?`, g.owner, g.epoch).Scan(&token)
	if err == sql.ErrNoRows {
		return ErrUnauthorized
	}
	if err != nil {
		return err
	}
	owner, n, err := VerifyCatalogEpoch(token, r.cluster, r.root)
	if err != nil || owner != g.owner || n != g.epoch {
		return ErrUnauthorized
	}
	return nil
}
