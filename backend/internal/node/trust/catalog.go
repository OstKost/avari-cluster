package trust

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
)

// VerifyCatalogEpoch verifies an operator assignment, not a user grant.
// Experimental compact JWS payload: [type, cluster, node, epoch].
func VerifyCatalogEpoch(token, cluster string, operator ed25519.PublicKey) (string, int64, error) {
	const typ = "avari-catalog-epoch-v1"
	if len(operator) != ed25519.PublicKeySize || cluster == "" || len(token) > 16384 {
		return "", 0, ErrUnauthorized
	}
	raw, err := verifyJWS(token, typ, operator)
	if err != nil {
		return "", 0, ErrUnauthorized
	}
	values, ok := array(raw, 4)
	var domain, id, node string
	var epoch int64
	if !ok || !decode(values[0], &domain) || domain != typ || !decode(values[1], &id) || id != cluster || !decode(values[2], &node) || node == "" || json.Unmarshal(values[3], &epoch) != nil || epoch < 1 {
		return "", 0, ErrUnauthorized
	}
	return node, epoch, nil
}

// RecordCatalogEpoch serializes operator assignments with Membership changes.
// The CLI may publish the signed decision only after this transaction commits.
func (r *SignedRegistry) RecordCatalogEpoch(ctx context.Context, token, fenced string, reconciled bool) error {
	if !r.issuer {
		return ErrUnauthorized
	}
	node, n, err := VerifyCatalogEpoch(token, r.cluster, r.root)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var head int64
	if err := tx.QueryRowContext(ctx, "SELECT catalog_head FROM membership_issuer WHERE initialized=1").Scan(&head); err != nil {
		return err
	}
	var active bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM nodes WHERE node_id=? AND revoked=0 AND length(signing_key)=32)", node).Scan(&active); err != nil {
		return err
	}
	if !active || head < 0 || n < head || n-head > 1 {
		return ErrUnauthorized
	}
	previous := ""
	if head > 0 {
		var stored, prior string
		if err := tx.QueryRowContext(ctx, "SELECT token,previous FROM issuer_catalog WHERE epoch=?", head).Scan(&stored, &prior); err != nil {
			return err
		}
		owner, epoch, err := VerifyCatalogEpoch(stored, r.cluster, r.root)
		if err != nil || epoch != head {
			return ErrUnauthorized
		}
		if n == head {
			if stored != token || prior != fenced || reconciled != (head > 1) {
				return ErrUnauthorized
			}
			return nil
		}
		previous = owner
	}
	if previous != fenced || reconciled != (head > 0) {
		return ErrUnauthorized
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO issuer_catalog(epoch,previous,token) VALUES(?,?,?)", n, previous, token); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE membership_issuer SET catalog_head=? WHERE initialized=1", n); err != nil {
		return err
	}
	return tx.Commit()
}
