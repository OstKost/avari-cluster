package catalog

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	jose "github.com/go-jose/go-jose/v4"
)

const receiptType = "avari-catalog-result-v1"

type receipt struct {
	Cluster   string
	Owner     string
	Epoch     int64
	Operation string
	Intent    [32]byte
	Decision  Decision
}

func (r receipt) valid() bool {
	switch r.Decision.Status {
	case "Applied":
		return canonicalID(r.Decision.ID) && r.Decision.Version > 0
	case "Conflict", "Rejected":
		return r.Decision.ID == "" && r.Decision.Version == 0
	}
	return false
}

func (c *Catalog) receiptState(ctx context.Context, tx *sql.Tx, op string) (receipt, []byte, ed25519.PublicKey, error) {
	r := receipt{Cluster: c.cluster, Operation: op}
	var envelope []byte
	err := tx.QueryRowContext(ctx, `SELECT owner,epoch,envelope,status,user_id,version FROM catalog_commands WHERE operation=?`, op).Scan(&r.Owner, &r.Epoch, &envelope, &r.Decision.Status, &r.Decision.ID, &r.Decision.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil, nil, ErrNotFound
	}
	if err != nil {
		return r, nil, nil, err
	}
	owner, epoch, err := c.assignment(ctx, tx)
	if err != nil {
		return r, nil, nil, err
	}
	if r.Owner != owner || r.Epoch != epoch {
		return r, nil, nil, ErrEpoch
	}
	var key []byte
	if err := tx.QueryRowContext(ctx, "SELECT signing_key FROM nodes WHERE node_id=? AND revoked=0", owner).Scan(&key); err != nil {
		return r, nil, nil, err
	}
	if len(key) != ed25519.PublicKeySize {
		return r, nil, nil, trust.ErrUnauthorized
	}
	r.Intent = sha256.Sum256(envelope)
	return r, envelope, ed25519.PublicKey(key), nil
}

// PublishReceipt signs a terminal decision under the active Owner key.
func (c *Catalog) PublishReceipt(ctx context.Context, op string, key ed25519.PrivateKey) (string, error) {
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	r, _, pub, err := c.receiptState(ctx, tx, op)
	if err != nil {
		return "", err
	}
	if r.Owner != c.node || len(key) != ed25519.PrivateKeySize || !pub.Equal(key.Public()) {
		return "", trust.ErrUnauthorized
	}
	if !r.valid() {
		return "", ErrNotFound
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(receiptType))
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

// ImportReceipt accepts a current Owner decision for the exact local intent.
// A receipt advances operation status only. Projection replication is separate.
func (c *Catalog) ImportReceipt(ctx context.Context, op, token string) error {
	if len(token) > 4096 {
		return trust.ErrUnauthorized
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	local, envelope, pub, err := c.receiptState(ctx, tx, op)
	if err != nil {
		return err
	}
	if local.Owner == c.node {
		return trust.ErrUnauthorized
	}
	msg, err := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(msg.Signatures) != 1 {
		return trust.ErrUnauthorized
	}
	h := msg.Signatures[0].Protected
	if h.ExtraHeaders[jose.HeaderType] != receiptType || len(h.ExtraHeaders) != 1 || h.KeyID != "" || h.JSONWebKey != nil || h.Nonce != "" {
		return trust.ErrUnauthorized
	}
	payload, err := msg.Verify(pub)
	var incoming receipt
	if err != nil || json.Unmarshal(payload, &incoming) != nil || !incoming.valid() {
		return trust.ErrUnauthorized
	}
	expected := local
	expected.Decision = incoming.Decision
	if expected != incoming {
		return trust.ErrUnauthorized
	}
	if local.Decision != (Decision{Status: "AcceptedLocally"}) {
		if local.Decision != incoming.Decision {
			return ErrConflict
		}
		return nil
	}
	if incoming.Decision.Status == "Rejected" {
		if _, err := trust.VerifyCatalogCommand(ctx, tx, c.cluster, c.operator, envelope); !errors.Is(err, trust.ErrCatalogRevoked) {
			return trust.ErrUnauthorized
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE catalog_commands SET status=?,user_id=?,version=? WHERE operation=?", incoming.Decision.Status, incoming.Decision.ID, incoming.Decision.Version, op); err != nil {
		return err
	}
	return tx.Commit()
}
