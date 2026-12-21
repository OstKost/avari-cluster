package trust

import (
	"context"
	"database/sql"
	"time"
)

// CatalogReadPermit holds verified claims until the catalog transaction
// checks the exact grant against its local revocation snapshot.
type CatalogReadPermit struct {
	grant catalogGrant
	token string
	now   func() time.Time
}

func (p CatalogReadPermit) Scope() (cluster, owner string, epoch int64, user string) {
	return p.grant.cluster, p.grant.owner, p.grant.epoch, p.grant.user
}

func (p CatalogReadPermit) Check(ctx context.Context, tx *sql.Tx) error {
	if p.now == nil {
		return ErrUnauthorized
	}
	var active bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM grants WHERE grant_id=? AND grant_jws=? AND revoked=0)", p.grant.id, p.token).Scan(&active); err != nil {
		return err
	}
	now := p.now().Unix()
	if !active || now < p.grant.start || now >= p.grant.end {
		return ErrUnauthorized
	}
	return nil
}

func (v *Verifier) VerifyCatalogRead(node, nonce, target, user, token, proof string) (CatalogReadPermit, error) {
	const typ = "avari-catalog-read-v1"
	g, err := parseCatalogGrant(token, v.root)
	action := "list"
	if user != "" {
		action = "get"
	}
	if err != nil || node == "" || nonce == "" || target == "" || g.cluster != v.cluster || g.action != action || g.user != user {
		return CatalogReadPermit{}, ErrUnauthorized
	}
	raw, err := verifyJWS(proof, typ, g.subject)
	if err != nil {
		return CatalogReadPermit{}, ErrUnauthorized
	}
	expected := []string{typ, v.cluster, node, g.id, nonce, "GET", target}
	fields, ok := array(raw, len(expected))
	if !ok {
		return CatalogReadPermit{}, ErrUnauthorized
	}
	for i, s := range expected {
		var value string
		if !decode(fields[i], &value) || value != s {
			return CatalogReadPermit{}, ErrUnauthorized
		}
	}
	return CatalogReadPermit{g, token, v.now}, nil
}
