package admin

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/netip"
	"strings"

	cascadepkg "github.com/OstKost/avari-cluster/backend/internal/cascade"
)

// RoutingProposal is a user-submitted split-routing exception awaiting admin
// review. It never changes the datapath until an admin explicitly adds the
// rule to the cascade policy.
type RoutingProposal struct {
	ID        string `json:"id"`
	ActorID   string `json:"actor_id"`
	CascadeID string `json:"cascade_id"`
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	Action    string `json:"action"`
	Note      string `json:"note"`
	Status    string `json:"status"`
	DecidedBy string `json:"decided_by,omitempty"`
	DecidedAt string `json:"decided_at,omitempty"`
	Reason    string `json:"reason,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func normalizeRoutingRule(kind, value, action string) (string, string, string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	value = strings.TrimSpace(value)
	action = strings.TrimSpace(action)
	if action != string(cascadepkg.Direct) && action != string(cascadepkg.Cascade) {
		return "", "", "", ErrInvalid
	}
	switch kind {
	case "domain", "domain-suffix":
		value = strings.ToLower(strings.TrimPrefix(value, "."))
	case "ip-cidr":
		prefix, err := netip.ParsePrefix(value)
		if err != nil || !prefix.Addr().Is4() || prefix.Addr().Is4In6() {
			return "", "", "", ErrInvalid
		}
		value = prefix.Masked().String()
	default:
		return "", "", "", ErrInvalid
	}
	if len(value) == 0 || len(value) > 253 {
		return "", "", "", ErrInvalid
	}
	policy := cascadepkg.Policy{Version: 1, Rules: []cascadepkg.Rule{{Kind: kind, Value: value, Action: cascadepkg.Action(action)}}}
	if policy.Validate() != nil {
		return "", "", "", ErrInvalid
	}
	return kind, value, action, nil
}

// CreateRoutingProposal stores a validated, rate-limited user proposal.
func (s *Store) CreateRoutingProposal(ctx context.Context, actorID, cascadeID, kind, value, action, note string) (RoutingProposal, error) {
	if actorID == "" || cascadeID == "" || !ValidID(cascadeID) || len(note) > 500 {
		return RoutingProposal{}, ErrInvalid
	}
	kind, value, action, err := normalizeRoutingRule(kind, value, action)
	if err != nil {
		return RoutingProposal{}, err
	}
	var pending int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM routing_proposals WHERE actor_id=? AND status='pending'`, actorID).Scan(&pending); err != nil {
		return RoutingProposal{}, err
	}
	if pending >= 20 {
		return RoutingProposal{}, ErrLimitExceeded
	}
	idBytes := make([]byte, 12)
	if _, err := rand.Read(idBytes); err != nil {
		return RoutingProposal{}, err
	}
	id := "prop-" + hex.EncodeToString(idBytes)
	ts := s.timestamp()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO routing_proposals(proposal_id,actor_id,cascade_id,kind,value,action,note,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,'pending',?,?)`,
		id, actorID, cascadeID, kind, value, action, strings.TrimSpace(note), ts, ts); err != nil {
		return RoutingProposal{}, err
	}
	return s.routingProposal(ctx, id)
}

func (s *Store) routingProposal(ctx context.Context, id string) (RoutingProposal, error) {
	var p RoutingProposal
	err := s.db.QueryRowContext(ctx, `SELECT proposal_id,actor_id,cascade_id,kind,value,action,note,status,decided_by,decided_at,reason,created_at,updated_at FROM routing_proposals WHERE proposal_id=?`, id).
		Scan(&p.ID, &p.ActorID, &p.CascadeID, &p.Kind, &p.Value, &p.Action, &p.Note, &p.Status, &p.DecidedBy, &p.DecidedAt, &p.Reason, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return RoutingProposal{}, ErrNotFound
	}
	return p, err
}

// ListRoutingProposals returns all proposals for admins or only the actor's
// own proposals when actorID is non-empty.
func (s *Store) ListRoutingProposals(ctx context.Context, actorID string) ([]RoutingProposal, error) {
	query := `SELECT proposal_id,actor_id,cascade_id,kind,value,action,note,status,decided_by,decided_at,reason,created_at,updated_at FROM routing_proposals`
	args := []any{}
	if actorID != "" {
		query += ` WHERE actor_id=?`
		args = append(args, actorID)
	}
	query += ` ORDER BY CASE status WHEN 'pending' THEN 0 ELSE 1 END, created_at DESC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RoutingProposal{}
	for rows.Next() {
		var p RoutingProposal
		if err := rows.Scan(&p.ID, &p.ActorID, &p.CascadeID, &p.Kind, &p.Value, &p.Action, &p.Note, &p.Status, &p.DecidedBy, &p.DecidedAt, &p.Reason, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DecideRoutingProposal marks a pending proposal approved or rejected.
func (s *Store) DecideRoutingProposal(ctx context.Context, id, decision, actorID, reason string) (RoutingProposal, error) {
	if decision != "approved" && decision != "rejected" || actorID == "" || len(reason) > 500 {
		return RoutingProposal{}, ErrInvalid
	}
	var status string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM routing_proposals WHERE proposal_id=?`, id).Scan(&status); errors.Is(err, sql.ErrNoRows) {
		return RoutingProposal{}, ErrNotFound
	} else if err != nil {
		return RoutingProposal{}, err
	}
	if status != "pending" {
		return RoutingProposal{}, ErrConflict
	}
	ts := s.timestamp()
	res, err := s.db.ExecContext(ctx, `UPDATE routing_proposals SET status=?,decided_by=?,decided_at=?,reason=?,updated_at=? WHERE proposal_id=? AND status='pending'`,
		decision, actorID, ts, strings.TrimSpace(reason), ts, id)
	if err != nil {
		return RoutingProposal{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return RoutingProposal{}, ErrConflict
	}
	return s.routingProposal(ctx, id)
}

// DeleteRoutingProposal removes a proposal. Users may cancel only their own
// pending proposal; admins may remove any proposal.
func (s *Store) DeleteRoutingProposal(ctx context.Context, id, actorID string, admin bool) error {
	p, err := s.routingProposal(ctx, id)
	if err != nil {
		return err
	}
	if !admin && (p.ActorID != actorID || p.Status != "pending") {
		return ErrForbidden
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM routing_proposals WHERE proposal_id=?`, id)
	return err
}
