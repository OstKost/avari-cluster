package catalog

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	jose "github.com/go-jose/go-jose/v4"
)

const (
	PageLimit       = 16
	catalogPageType = "avari-catalog-page-v1"
)

// CatalogPageRow is one Owner-confirmed user version, including tombstones.
type CatalogPageRow struct {
	Sequence int64
	ID       string
	Name     string
	Version  int64
	Deleted  bool
}

// Page is a bounded projection scan pinned to an Owner feed head.
type CatalogPage struct {
	Owner string
	Epoch int64
	After int64
	Head  int64
	Rows  []CatalogPageRow
}

type signedCatalogPage struct {
	Cluster string
	Limit   int
	Page    CatalogPage
}

func (p CatalogPage) valid(limit int) bool {
	if !valid(p.Owner) || len(p.Owner) > 128 || p.Epoch < 1 || p.After < 0 || p.Head < p.After || limit < 1 || limit > PageLimit || len(p.Rows) > limit {
		return false
	}
	cursor := p.After
	versions := map[string]int64{}
	for _, r := range p.Rows {
		if !canonicalID(r.ID) || r.Version < 1 || r.Sequence <= cursor || r.Sequence > p.Head {
			return false
		}
		if previous, ok := versions[r.ID]; ok && r.Version <= previous {
			return false
		}
		versions[r.ID] = r.Version
		if r.Deleted {
			if r.Name != "" {
				return false
			}
		} else if !valid(r.Name) {
			return false
		}
		cursor = r.Sequence
	}
	return true
}

// PublishPage signs a bounded page from the local Owner projection feed.
// The transport must authenticate the requesting Member independently.
func (c *Catalog) PublishPage(ctx context.Context, after, head int64, limit int, key ed25519.PrivateKey) (string, error) {
	if after < 0 || head < 0 || limit < 1 || limit > PageLimit {
		return "", ErrInvalid
	}
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	owner, epoch, err := c.assignment(ctx, tx)
	if err != nil {
		return "", err
	}
	if owner != c.node {
		return "", ErrEpoch
	}
	ready, err := ownerReady(ctx, tx, owner, epoch)
	if err != nil {
		return "", err
	}
	if !ready {
		return "", ErrEpoch
	}
	if len(key) != ed25519.PrivateKeySize {
		return "", trust.ErrUnauthorized
	}
	pub, err := ownerKey(ctx, tx, owner)
	if err != nil {
		return "", err
	}
	if !pub.Equal(key.Public()) {
		return "", trust.ErrUnauthorized
	}
	if head == 0 {
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM catalog_feed").Scan(&head); err != nil {
			return "", err
		}
	}
	if head < after {
		return "", ErrInvalid
	}
	rows, err := tx.QueryContext(ctx, `SELECT seq,id,name,version,deleted FROM catalog_feed
 WHERE seq>? AND seq<=? ORDER BY seq LIMIT ?`, after, head, limit)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	page := CatalogPage{Owner: owner, Epoch: epoch, After: after, Head: head}
	for rows.Next() {
		var row CatalogPageRow
		var deleted int
		if err := rows.Scan(&row.Sequence, &row.ID, &row.Name, &row.Version, &deleted); err != nil {
			return "", err
		}
		if deleted != 0 && deleted != 1 {
			return "", ErrInvalid
		}
		row.Deleted = deleted == 1
		page.Rows = append(page.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if !page.valid(limit) {
		return "", ErrInvalid
	}
	payload, err := json.Marshal(signedCatalogPage{Cluster: c.cluster, Limit: limit, Page: page})
	if err != nil {
		return "", err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(catalogPageType))
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

func ownerKey(ctx context.Context, tx *sql.Tx, owner string) (ed25519.PublicKey, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT signing_key FROM nodes WHERE node_id=? AND revoked=0", owner).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, trust.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, trust.ErrUnauthorized
	}
	return ed25519.PublicKey(raw), nil
}

// ImportPage verifies an Owner-signed projection page and atomically advances
// the replica state. Pending intents remain in their separate tables.
func (c *Catalog) ImportPage(ctx context.Context, token string, limit int) error {
	if limit < 1 || limit > PageLimit {
		return ErrInvalid
	}
	if len(token) == 0 || len(token) > 65536 {
		return trust.ErrUnauthorized
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	owner, epoch, err := c.assignment(ctx, tx)
	if err != nil {
		return err
	}
	if owner == c.node {
		return trust.ErrUnauthorized
	}
	pub, err := ownerKey(ctx, tx, owner)
	if err != nil {
		return err
	}
	msg, err := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(msg.Signatures) != 1 {
		return trust.ErrUnauthorized
	}
	h := msg.Signatures[0].Protected
	if h.ExtraHeaders[jose.HeaderType] != catalogPageType || len(h.ExtraHeaders) != 1 || h.KeyID != "" || h.JSONWebKey != nil || h.Nonce != "" {
		return trust.ErrUnauthorized
	}
	raw, err := msg.Verify(pub)
	if err != nil {
		return trust.ErrUnauthorized
	}
	var data signedCatalogPage
	if json.Unmarshal(raw, &data) != nil {
		return trust.ErrUnauthorized
	}
	if data.Page.Owner != owner || data.Page.Epoch != epoch {
		return ErrEpoch
	}
	if data.Cluster != c.cluster || data.Limit != limit || !data.Page.valid(limit) {
		return trust.ErrUnauthorized
	}
	canonical, err := json.Marshal(data)
	if err != nil || !bytes.Equal(raw, canonical) {
		return trust.ErrUnauthorized
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM catalog_replica WHERE NOT(owner=? AND epoch=?)", owner, epoch); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM catalog_replica_state WHERE NOT(owner=? AND epoch=?)", owner, epoch); err != nil {
		return err
	}
	var cursor, scanHead int64
	var synced int
	err = tx.QueryRowContext(ctx, "SELECT cursor,scan_head,synced FROM catalog_replica_state WHERE owner=? AND epoch=?", owner, epoch).Scan(&cursor, &scanHead, &synced)
	if errors.Is(err, sql.ErrNoRows) {
		cursor, scanHead, synced = 0, 0, 0
	} else if err != nil {
		return err
	}
	page := data.Page
	if page.After != cursor {
		return ErrConflict
	}
	if scanHead == 0 {
		scanHead = page.Head
	} else if page.Head != scanHead {
		return ErrConflict
	}
	for _, row := range page.Rows {
		flag := 0
		if row.Deleted {
			flag = 1
		}
		var oldName string
		var oldVersion int64
		var oldDeleted int
		err := tx.QueryRowContext(ctx, "SELECT name,version,deleted FROM catalog_replica WHERE owner=? AND epoch=? AND id=?", owner, epoch, row.ID).Scan(&oldName, &oldVersion, &oldDeleted)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if _, err := tx.ExecContext(ctx, "INSERT INTO catalog_replica(owner,epoch,id,name,version,deleted) VALUES(?,?,?,?,?,?)", owner, epoch, row.ID, row.Name, row.Version, flag); err != nil {
				return err
			}
		case err != nil:
			return err
		case row.Version < oldVersion:
			return ErrConflict
		case row.Version == oldVersion:
			if row.Name != oldName || flag != oldDeleted {
				return ErrConflict
			}
		case oldDeleted == 1:
			return ErrConflict
		default:
			if _, err := tx.ExecContext(ctx, "UPDATE catalog_replica SET name=?,version=?,deleted=? WHERE owner=? AND epoch=? AND id=?", row.Name, row.Version, flag, owner, epoch, row.ID); err != nil {
				return err
			}
		}
	}
	if len(page.Rows) < limit {
		cursor, scanHead, synced = page.Head, 0, 1
	} else {
		cursor, synced = page.Rows[len(page.Rows)-1].Sequence, 0
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO catalog_replica_state(owner,epoch,cursor,scan_head,synced)
 VALUES(?,?,?,?,?) ON CONFLICT(owner,epoch) DO UPDATE SET
 cursor=excluded.cursor,scan_head=excluded.scan_head,synced=excluded.synced`,
		owner, epoch, cursor, scanHead, synced); err != nil {
		return err
	}
	return tx.Commit()
}

func (c *Catalog) pageCursor(ctx context.Context, owner string, epoch int64) (int64, int64, error) {
	var cursor, head int64
	err := c.db.QueryRowContext(ctx, "SELECT cursor,scan_head FROM catalog_replica_state WHERE owner=? AND epoch=?", owner, epoch).Scan(&cursor, &head)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return cursor, head, err
}

type PageSource interface {
	CatalogPage(context.Context, int64, int64) (string, error)
}

// PullPages reconciles the local projection with the current Owner over
// bounded signed pages. An epoch change resets the request cursor.
func (c *Catalog) PullPages(ctx context.Context, interval time.Duration, peers map[string]PageSource, onError func(error)) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		owner, epoch, err := c.Current(ctx)
		if err != nil || owner == c.node {
			continue
		}
		source := peers[owner]
		if source == nil {
			continue
		}
		after, head, err := c.pageCursor(ctx, owner, epoch)
		if err != nil {
			if onError != nil {
				onError(err)
			}
			continue
		}
		call, cancel := context.WithTimeout(ctx, 2*time.Second)
		token, err := source.CatalogPage(call, after, head)
		cancel()
		if err == nil {
			err = c.ImportPage(ctx, token, PageLimit)
		}
		if err != nil && ctx.Err() == nil && onError != nil {
			onError(err)
		}
	}
}
