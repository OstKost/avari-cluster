package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/google/uuid"
)

var ErrNotFound = errors.New("catalog user not found")

// ReadScope must be derived by the caller from verified grants and policy.
// All and IDs are mutually exclusive. Never decode this from client input.
type ReadScope struct {
	Cluster, Owner string
	Epoch          int64
	All            bool
	IDs            []string
	permit         *trust.CatalogReadPermit
}

func SignedScope(p trust.CatalogReadPermit) ReadScope {
	cluster, owner, epoch, id := p.Scope()
	scope := ReadScope{Cluster: cluster, Owner: owner, Epoch: epoch, All: id == "", permit: &p}
	if id != "" {
		scope.IDs = []string{id}
	}
	return scope
}

type ReadState struct {
	Owner string `json:"owner_id"`
	Epoch int64  `json:"catalog_epoch"`
	Stale bool   `json:"stale"`
}

type Page struct {
	ReadState
	Users     []User `json:"users"`
	NextAfter string `json:"next_after,omitempty"`
}
type Detail struct {
	ReadState
	User User `json:"user"`
}

func canonicalID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

func (c *Catalog) Get(ctx context.Context, scope ReadScope, id string) (Detail, error) {
	if !canonicalID(id) {
		return Detail{}, ErrInvalid
	}
	p, err := c.read(ctx, scope, id, "", 1)
	if err != nil {
		return Detail{}, err
	}
	if len(p.Users) == 0 {
		return Detail{}, ErrNotFound
	}
	return Detail{p.ReadState, p.Users[0]}, nil
}

func (c *Catalog) List(ctx context.Context, scope ReadScope, after string, limit int) (Page, error) {
	if limit < 1 || limit > 100 || after != "" && !canonicalID(after) {
		return Page{}, ErrInvalid
	}
	return c.read(ctx, scope, "", after, limit)
}

func (c *Catalog) read(ctx context.Context, scope ReadScope, id, after string, limit int) (Page, error) {
	if scope.Cluster != c.cluster || scope.All == (len(scope.IDs) > 0) {
		return Page{}, trust.ErrUnauthorized
	}
	for _, allowed := range scope.IDs {
		if !canonicalID(allowed) {
			return Page{}, trust.ErrUnauthorized
		}
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return Page{}, err
	}
	defer tx.Rollback()
	if scope.permit != nil {
		cluster, boundOwner, boundEpoch, boundID := scope.permit.Scope()
		if cluster != scope.Cluster || boundOwner != scope.Owner || boundEpoch != scope.Epoch || id != boundID || scope.All != (boundID == "") || !scope.All && (len(scope.IDs) != 1 || scope.IDs[0] != boundID) {
			return Page{}, trust.ErrUnauthorized
		}
		if err := scope.permit.Check(ctx, tx); err != nil {
			return Page{}, err
		}
	}
	owner, epoch, err := c.assignment(ctx, tx)
	if err != nil {
		return Page{}, err
	}
	if owner != scope.Owner || epoch != scope.Epoch {
		return Page{}, trust.ErrUnauthorized
	}
	// Filter before pagination, including the extra row used to detect continuation.
	var query string
	var args []any
	stale := true
	if owner == c.node {
		// The assigned Owner serves local state as fresh only after operator
		// reconciliation of a new handoff epoch.
		ready, err := ownerReady(ctx, tx, owner, epoch)
		if err != nil {
			return Page{}, err
		}
		stale = !ready
		query = `SELECT u.id,u.name,u.version FROM catalog_users u WHERE u.id>? AND u.name<>''
 AND NOT EXISTS(SELECT 1 FROM catalog_tombstones t WHERE t.id=u.id)`
		args = []any{after}
	} else {
		var synced int
		err := tx.QueryRowContext(ctx, "SELECT synced FROM catalog_replica_state WHERE owner=? AND epoch=?", owner, epoch).Scan(&synced)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Page{}, err
		}
		stale = err != nil || synced != 1
		query = `SELECT u.id,u.name,u.version FROM catalog_replica u
 WHERE u.owner=? AND u.epoch=? AND u.deleted=0 AND u.id>? AND u.name<>''`
		args = []any{owner, epoch, after}
	}
	if id != "" {
		query += " AND u.id=?"
		args = append(args, id)
	}
	if !scope.All {
		allowed, err := json.Marshal(scope.IDs)
		if err != nil {
			return Page{}, err
		}
		query += " AND u.id IN (SELECT value FROM json_each(?))"
		args = append(args, string(allowed))
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY u.id LIMIT ?", append(args, limit+1)...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	p := Page{ReadState: ReadState{Owner: owner, Epoch: epoch, Stale: stale}, Users: make([]User, 0, limit)}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.Version); err != nil {
			return Page{}, err
		}
		if len(p.Users) == limit {
			p.NextAfter = p.Users[limit-1].ID
			break
		}
		p.Users = append(p.Users, u)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	return p, nil
}
