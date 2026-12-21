package catalog

import (
	"context"
	"database/sql"
	"errors"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

var ErrEpoch = errors.New("catalog owner epoch mismatch")

// ApplyEpoch installs an operator decision. The operator must fence the
// previous writer and reconcile state before signing a transfer.
func (c *Catalog) ApplyEpoch(ctx context.Context, token string) error {
	owner, n, err := trust.VerifyCatalogEpoch(token, c.cluster, c.operator)
	if err != nil || !valid(owner) {
		return ErrEpoch
	}
	res, err := c.db.ExecContext(ctx, `INSERT INTO catalog_epoch(singleton,cluster,operator,epoch,token)
 VALUES(1,?,?,?,?) ON CONFLICT(singleton) DO UPDATE SET epoch=excluded.epoch,token=excluded.token
 WHERE cluster=excluded.cluster AND operator=excluded.operator AND
 (epoch<excluded.epoch OR (epoch=excluded.epoch AND token=excluded.token))`, c.cluster, []byte(c.operator), n, token)
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ErrEpoch
	}
	return nil
}

// write checks the signed assignment inside the mutation transaction.
// SQLite cannot promote a stale read snapshot to a writer.
func (c *Catalog) write(ctx context.Context, expected int64) (*sql.Tx, error) {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	var token string
	err = tx.QueryRowContext(ctx, "SELECT token FROM catalog_epoch WHERE singleton=1 AND cluster=? AND operator=? AND epoch=?", c.cluster, []byte(c.operator), expected).Scan(&token)
	if err != nil {
		tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrEpoch
		}
		return nil, err
	}
	owner, n, err := trust.VerifyCatalogEpoch(token, c.cluster, c.operator)
	if err != nil || owner != c.node || n != expected {
		tx.Rollback()
		return nil, ErrEpoch
	}
	return tx, nil
}
