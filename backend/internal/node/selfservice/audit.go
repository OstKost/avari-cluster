package selfservice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type AuditEvent struct {
	Sequence    int64  `json:"sequence"`
	At          string `json:"at"`
	OperationID string `json:"operation_id"`
	ActorID     string `json:"actor_id"`
	Action      string `json:"action"`
	ResourceID  string `json:"resource_id"`
	Outcome     string `json:"outcome"`
	DetailsJSON string `json:"details_json,omitempty"`
}

func writeAudit(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, operationID, actor, action, resourceID, outcome string, details any, now time.Time) error {
	if operationID == "" {
		operationID = "inline:" + resourceID
	}
	raw, _ := json.Marshal(details)
	_, err := q.ExecContext(ctx, `INSERT INTO selfservice_audit(at,operation_id,actor_id,action,resource_id,outcome,details_json)
 VALUES(?,?,?,?,?,?,?)`, fmtTime(now), operationID, actor, action, resourceID, outcome, string(raw))
	return err
}

func (s *Store) AuditEvents(ctx context.Context, resourceID string) ([]AuditEvent, error) {
	query := `SELECT sequence,at,operation_id,actor_id,action,resource_id,outcome,COALESCE(details_json,'') FROM selfservice_audit`
	args := []any{}
	if resourceID != "" {
		query += ` WHERE resource_id=?`
		args = append(args, resourceID)
	}
	query += ` ORDER BY sequence`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AuditEvent, 0)
	for rows.Next() {
		var e AuditEvent
		if err := rows.Scan(&e.Sequence, &e.At, &e.OperationID, &e.ActorID, &e.Action, &e.ResourceID, &e.Outcome, &e.DetailsJSON); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ReservedCount counts unfinished reservations (reserved and pending).
func (s *Store) ReservedCount(ctx context.Context, accountID string) (int64, error) {
	if !valid(accountID) {
		return 0, ErrInvalid
	}
	var count int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM limit_reservations WHERE account_id=? AND state IN ('reserved','pending')`, accountID).Scan(&count)
	return count, err
}

// MarkReservationPending records an unknown outcome that must be reconciled.
func (s *Store) MarkReservationPending(ctx context.Context, operationID string, now time.Time) (Reservation, error) {
	if !valid(operationID) {
		return Reservation{}, ErrInvalid
	}
	now = normalizeNow(now)
	var out Reservation
	err := s.withImmediate(ctx, func(conn *sql.Conn) error {
		r, err := scanReservation(conn.QueryRowContext(ctx, `SELECT reservation_id,account_id,operation_id,request_id,state,reason,expires_at,created_at,updated_at FROM limit_reservations WHERE operation_id=?`, operationID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch r.State {
		case "reserved":
			if _, err := conn.ExecContext(ctx, `UPDATE limit_reservations SET state='pending',updated_at=? WHERE operation_id=?`, fmtTime(now), operationID); err != nil {
				return err
			}
			r.State, r.UpdatedAt = "pending", fmtTime(now)
			out = r
			return nil
		case "pending":
			out = r
			return nil
		default:
			return ErrReservationClosed
		}
	})
	return out, err
}

// ListRequests lists requests, optionally filtered by account and status.
func (s *Store) ListRequests(ctx context.Context, accountID, status string, cursor, limit int) ([]ProfileRequest, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if cursor < 0 {
		return nil, ErrInvalid
	}
	query := `SELECT request_id,account_id,operation_id,requested_profile_json,reason,device,balance_snapshot_minor,limit_snapshot_json,status,decision,decision_reason,decided_by,decided_at,created_at,version FROM profile_requests WHERE 1=1`
	args := []any{}
	if accountID != "" {
		query += ` AND account_id=?`
		args = append(args, accountID)
	}
	if status != "" {
		switch status {
		case "pending", "approved", "rejected", "expired", "applied":
		default:
			return nil, ErrInvalid
		}
		query += ` AND status=?`
		args = append(args, status)
	}
	query += ` ORDER BY created_at DESC,request_id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, cursor)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ProfileRequest, 0)
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
