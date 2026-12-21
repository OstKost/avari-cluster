// Package selfservice implements the M21 Self Service limits, reservations and
// request contracts from ADR-033 and the v0.8 M19-M21 contract.
package selfservice

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	RoleStandard  = "standard"
	RolePremium   = "premium"
	RoleTest      = "test"
	RoleExclusive = "exclusive"
	RoleAdmin     = "admin"

	RolePolicyVersion = "roles-v1"
	GrantTTL          = 7 * 24 * time.Hour
	DefaultReserveTTL = 15 * time.Minute
)

var (
	ErrInvalid           = errors.New("invalid self-service input")
	ErrNotFound          = errors.New("self-service record not found")
	ErrLimitExceeded     = errors.New("profile limit exceeded")
	ErrVersionConflict   = errors.New("limit version conflict")
	ErrOperationConflict = errors.New("operation ID reuse with different payload")
	ErrReservationClosed = errors.New("reservation is already finalized")
	ErrRequestDecided    = errors.New("request is already decided")
	ErrGrantUsed         = errors.New("grant is already used")
	ErrGrantExpired      = errors.New("grant is expired")
)

type Limit struct {
	AccountID         string
	LimitCount        int64
	Unlimited         bool
	RolePolicyVersion string
	Version           int64
	UpdatedAt         string
	UpdatedBy         string
}

// LimitForRoles returns the role-derived default limit. Combined roles take
// the maximum available limit; unlimited applies only with admin/exclusive.
func LimitForRoles(roles []string) (limit int64, unlimited bool) {
	for _, raw := range roles {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case RoleAdmin, RoleExclusive:
			return 0, true
		case RolePremium:
			if limit < 20 {
				limit = 20
			}
		case RoleStandard:
			if limit < 6 {
				limit = 6
			}
		case RoleTest:
			if limit < 1 {
				limit = 1
			}
		}
	}
	return limit, false
}

type Reservation struct {
	ReservationID string
	AccountID     string
	OperationID   string
	RequestID     string
	State         string
	Reason        string
	ExpiresAt     string
	CreatedAt     string
	UpdatedAt     string
}

type ReserveRequest struct {
	ReservationID        string
	AccountID            string
	OperationID          string
	RequestID            string
	ActiveProfiles       int64
	ExpectedLimitVersion int64
	Reason               string
	TTL                  time.Duration
	Now                  time.Time
}

type UpdateLimitRequest struct {
	AccountID       string
	LimitCount      int64
	Unlimited       bool
	ExpectedVersion int64
	ActiveProfiles  int64
	Actor           string
	Reason          string
	OperationID     string
	Now             time.Time
}

type ProfileRequest struct {
	RequestID            string    `json:"request_id"`
	AccountID            string    `json:"account_id"`
	OperationID          string    `json:"operation_id"`
	RequestedProfileJSON string    `json:"requested_profile_json"`
	Reason               string    `json:"reason"`
	Device               string    `json:"device,omitempty"`
	BalanceSnapshotMinor *int64    `json:"balance_snapshot_minor,omitempty"`
	LimitSnapshotJSON    string    `json:"limit_snapshot_json,omitempty"`
	Status               string    `json:"status"`
	Decision             string    `json:"decision,omitempty"`
	DecisionReason       string    `json:"decision_reason,omitempty"`
	DecidedBy            string    `json:"decided_by,omitempty"`
	DecidedAt            string    `json:"decided_at,omitempty"`
	CreatedAt            string    `json:"created_at"`
	Version              int64     `json:"version"`
	Now                  time.Time `json:"-"`
}

type DecideRequest struct {
	Decision        string // one_time | increase_limit | reject
	NewLimit        int64
	Unlimited       bool
	Reason          string
	DecidedBy       string
	OperationID     string
	ExpectedVersion int64
	Now             time.Time
}

type Grant struct {
	GrantID         string `json:"grant_id"`
	RequestID       string `json:"request_id"`
	AccountID       string `json:"account_id"`
	ExpiresAt       string `json:"expires_at"`
	UsedAt          string `json:"used_at,omitempty"`
	UsedOperationID string `json:"used_operation_id,omitempty"`
	CreatedAt       string `json:"created_at"`
}

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS account_limits (
  account_id TEXT PRIMARY KEY NOT NULL,
  limit_count INTEGER CHECK (limit_count IS NULL OR limit_count >= 0),
  unlimited INTEGER NOT NULL DEFAULT 0 CHECK (unlimited IN (0,1)),
  role_policy_version TEXT NOT NULL,
  version INTEGER NOT NULL CHECK (version >= 1),
  updated_at TEXT NOT NULL,
  updated_by TEXT NOT NULL,
  CHECK ((unlimited = 1 AND limit_count IS NULL) OR (unlimited = 0 AND limit_count IS NOT NULL))
);

CREATE TABLE IF NOT EXISTS limit_reservations (
  reservation_id TEXT PRIMARY KEY NOT NULL,
  account_id TEXT NOT NULL,
  operation_id TEXT NOT NULL UNIQUE,
  request_id TEXT,
  state TEXT NOT NULL CHECK (state IN ('reserved','committed','released','expired','pending')),
  reason TEXT,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS limit_reservations_account_state
  ON limit_reservations(account_id, state);

CREATE TABLE IF NOT EXISTS profile_requests (
  request_id TEXT PRIMARY KEY NOT NULL,
  account_id TEXT NOT NULL,
  operation_id TEXT NOT NULL UNIQUE,
  requested_profile_json TEXT NOT NULL,
  reason TEXT NOT NULL,
  device TEXT,
  balance_snapshot_minor INTEGER,
  limit_snapshot_json TEXT,
  status TEXT NOT NULL CHECK (status IN ('pending','approved','rejected','expired','applied')),
  decision TEXT CHECK (decision IS NULL OR decision IN ('one_time','increase_limit','reject')),
  decision_reason TEXT,
  decided_by TEXT,
  decided_at TEXT,
  created_at TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
);
CREATE INDEX IF NOT EXISTS profile_requests_account_status
  ON profile_requests(account_id, status);

CREATE TABLE IF NOT EXISTS selfservice_audit (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  action TEXT NOT NULL,
  resource_id TEXT NOT NULL,
  outcome TEXT NOT NULL,
  details_json TEXT
);

CREATE TABLE IF NOT EXISTS request_grants (
  grant_id TEXT PRIMARY KEY NOT NULL,
  request_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  used_at TEXT,
  used_operation_id TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS request_grants_request
  ON request_grants(request_id);
`

func Open(ctx context.Context, db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("self-service schema: %w", err)
	}
	return &Store{db: db}, nil
}

func valid(s string) bool { return s != "" && strings.TrimSpace(s) == s }

func normalizeNow(now time.Time) time.Time {
	if now.IsZero() {
		return time.Now().UTC()
	}
	return now.UTC()
}

func fmtTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func (s *Store) withImmediate(ctx context.Context, fn func(*sql.Conn) error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if err := fn(conn); err != nil {
		conn.ExecContext(context.Background(), "ROLLBACK")
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		conn.ExecContext(context.Background(), "ROLLBACK")
		return err
	}
	return nil
}

func scanLimit(row interface{ Scan(...any) error }) (Limit, error) {
	var l Limit
	var limit sql.NullInt64
	var unlimited int
	if err := row.Scan(&l.AccountID, &limit, &unlimited, &l.RolePolicyVersion, &l.Version, &l.UpdatedAt, &l.UpdatedBy); err != nil {
		return Limit{}, err
	}
	l.Unlimited = unlimited == 1
	if limit.Valid {
		l.LimitCount = limit.Int64
	}
	return l, nil
}

// EnsureLimit inserts the role-derived default limit when no record exists.
func (s *Store) EnsureLimit(ctx context.Context, accountID string, roles []string, actor string, now time.Time) (Limit, error) {
	if !valid(accountID) || !valid(actor) {
		return Limit{}, ErrInvalid
	}
	now = normalizeNow(now)
	limit, unlimited := LimitForRoles(roles)
	var out Limit
	var existingErr error
	err := s.withImmediate(ctx, func(conn *sql.Conn) error {
		out, existingErr = scanLimit(conn.QueryRowContext(ctx, `SELECT account_id,limit_count,unlimited,role_policy_version,version,updated_at,updated_by FROM account_limits WHERE account_id=?`, accountID))
		if existingErr == nil {
			return nil
		}
		if !errors.Is(existingErr, sql.ErrNoRows) {
			return existingErr
		}
		var count any = limit
		if unlimited {
			count = nil
		}
		_, err := conn.ExecContext(ctx, `INSERT INTO account_limits(account_id,limit_count,unlimited,role_policy_version,version,updated_at,updated_by)
 VALUES(?,?,?,?,1,?,?)`, accountID, count, boolInt(unlimited), RolePolicyVersion, fmtTime(now), actor)
		if err != nil {
			return err
		}
		out = Limit{AccountID: accountID, LimitCount: limit, Unlimited: unlimited, RolePolicyVersion: RolePolicyVersion, Version: 1, UpdatedAt: fmtTime(now), UpdatedBy: actor}
		return nil
	})
	return out, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) GetLimit(ctx context.Context, accountID string) (Limit, error) {
	if !valid(accountID) {
		return Limit{}, ErrInvalid
	}
	l, err := scanLimit(s.db.QueryRowContext(ctx, `SELECT account_id,limit_count,unlimited,role_policy_version,version,updated_at,updated_by FROM account_limits WHERE account_id=?`, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return Limit{}, ErrNotFound
	}
	return l, err
}

func scanReservation(row interface{ Scan(...any) error }) (Reservation, error) {
	var r Reservation
	var requestID, reason sql.NullString
	err := row.Scan(&r.ReservationID, &r.AccountID, &r.OperationID, &requestID, &r.State, &reason, &r.ExpiresAt, &r.CreatedAt, &r.UpdatedAt)
	r.RequestID, r.Reason = requestID.String, reason.String
	return r, err
}

// Reserve atomically checks active profiles plus unfinished reservations
// against the account limit and reserves one place. Repeated OperationID with
// the same payload returns the existing reservation and created=false.
func (s *Store) Reserve(ctx context.Context, req ReserveRequest) (Reservation, bool, error) {
	if !valid(req.AccountID) || !valid(req.OperationID) || req.ActiveProfiles < 0 {
		return Reservation{}, false, ErrInvalid
	}
	now := normalizeNow(req.Now)
	ttl := req.TTL
	if ttl <= 0 {
		ttl = DefaultReserveTTL
	}
	expires := fmtTime(now.Add(ttl))
	reservationID := req.ReservationID
	if reservationID == "" {
		id, err := uuid.NewRandom()
		if err != nil {
			return Reservation{}, false, err
		}
		reservationID = id.String()
	}
	var out Reservation
	var created bool
	err := s.withImmediate(ctx, func(conn *sql.Conn) error {
		existing, err := scanReservation(conn.QueryRowContext(ctx, `SELECT reservation_id,account_id,operation_id,request_id,state,reason,expires_at,created_at,updated_at FROM limit_reservations WHERE operation_id=?`, req.OperationID))
		if err == nil {
			if existing.AccountID != req.AccountID || existing.RequestID != req.RequestID || existing.Reason != req.Reason {
				return ErrOperationConflict
			}
			out, created = existing, false
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		limit, err := scanLimit(conn.QueryRowContext(ctx, `SELECT account_id,limit_count,unlimited,role_policy_version,version,updated_at,updated_by FROM account_limits WHERE account_id=?`, req.AccountID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrLimitExceeded
		}
		if err != nil {
			return err
		}
		if !limit.Unlimited {
			if req.ExpectedLimitVersion > 0 && limit.Version != req.ExpectedLimitVersion {
				return ErrVersionConflict
			}
			var reserved int64
			if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM limit_reservations WHERE account_id=? AND state IN ('reserved','pending')`, req.AccountID).Scan(&reserved); err != nil {
				return err
			}
			if req.ActiveProfiles+reserved+1 > limit.LimitCount {
				return ErrLimitExceeded
			}
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO limit_reservations(reservation_id,account_id,operation_id,request_id,state,reason,expires_at,created_at,updated_at)
 VALUES(?,?,?,?,?,?,?,?,?)`, reservationID, req.AccountID, req.OperationID, nullString(req.RequestID), "reserved", nullString(req.Reason), expires, fmtTime(now), fmtTime(now))
		if err != nil {
			return err
		}
		out = Reservation{ReservationID: reservationID, AccountID: req.AccountID, OperationID: req.OperationID, RequestID: req.RequestID, State: "reserved", Reason: req.Reason, ExpiresAt: expires, CreatedAt: fmtTime(now), UpdatedAt: fmtTime(now)}
		created = true
		return nil
	})
	return out, created, err
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// CommitReservation converts a reserved place to an active profile marker.
func (s *Store) CommitReservation(ctx context.Context, operationID string, now time.Time) (Reservation, error) {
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
		case "committed":
			out = r
			return nil
		case "reserved", "pending":
			_, err = conn.ExecContext(ctx, `UPDATE limit_reservations SET state='committed',updated_at=? WHERE operation_id=?`, fmtTime(now), operationID)
			r.State, r.UpdatedAt = "committed", fmtTime(now)
			out = r
			return err
		default:
			return ErrReservationClosed
		}
	})
	return out, err
}

// ReleaseReservation frees a reservation on final rejection; repeating release
// is idempotent. A committed reservation cannot be released here.
func (s *Store) ReleaseReservation(ctx context.Context, operationID, reason string, now time.Time) (Reservation, error) {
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
		case "released":
			out = r
			return nil
		case "reserved", "pending":
			_, err = conn.ExecContext(ctx, `UPDATE limit_reservations SET state='released',reason=?,updated_at=? WHERE operation_id=?`, nullString(reason), fmtTime(now), operationID)
			r.State, r.Reason, r.UpdatedAt = "released", reason, fmtTime(now)
			out = r
			return err
		default:
			return ErrReservationClosed
		}
	})
	return out, err
}

// UpdateLimit changes the account limit with optimistic concurrency and releases
// unfinished reservations that no longer fit after a reduction.
func (s *Store) UpdateLimit(ctx context.Context, req UpdateLimitRequest) (Limit, error) {
	if !valid(req.AccountID) || !valid(req.Actor) || req.ExpectedVersion < 1 || req.ActiveProfiles < 0 || (!req.Unlimited && req.LimitCount < 0) {
		return Limit{}, ErrInvalid
	}
	now := normalizeNow(req.Now)
	var out Limit
	err := s.withImmediate(ctx, func(conn *sql.Conn) error {
		current, err := scanLimit(conn.QueryRowContext(ctx, `SELECT account_id,limit_count,unlimited,role_policy_version,version,updated_at,updated_by FROM account_limits WHERE account_id=?`, req.AccountID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if current.Version != req.ExpectedVersion {
			return ErrVersionConflict
		}
		var count any = req.LimitCount
		if req.Unlimited {
			count = nil
		}
		if _, err := conn.ExecContext(ctx, `UPDATE account_limits SET limit_count=?,unlimited=?,version=version+1,updated_at=?,updated_by=? WHERE account_id=? AND version=?`,
			count, boolInt(req.Unlimited), fmtTime(now), req.Actor, req.AccountID, req.ExpectedVersion); err != nil {
			return err
		}
		next := current
		next.LimitCount, next.Unlimited, next.Version, next.UpdatedAt, next.UpdatedBy = req.LimitCount, req.Unlimited, current.Version+1, fmtTime(now), req.Actor
		if !req.Unlimited {
			allowed := req.LimitCount - req.ActiveProfiles
			if allowed < 0 {
				allowed = 0
			}
			rows, err := conn.QueryContext(ctx, `SELECT reservation_id FROM limit_reservations WHERE account_id=? AND state IN ('reserved','pending') ORDER BY created_at DESC, reservation_id DESC`, req.AccountID)
			if err != nil {
				return err
			}
			var ids []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				ids = append(ids, id)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()
			for i := allowed; i < int64(len(ids)); i++ {
				if _, err := conn.ExecContext(ctx, `UPDATE limit_reservations SET state='released',reason=?,updated_at=? WHERE reservation_id=?`, "limit_reduced", fmtTime(now), ids[i]); err != nil {
					return err
				}
			}
		}
		out = next
		return writeAudit(ctx, conn, req.OperationID, req.Actor, "limit.update", req.AccountID, "ok", map[string]any{
			"limit_count": req.LimitCount, "unlimited": req.Unlimited, "reason": req.Reason, "version": out.Version,
		}, now)
	})
	return out, err
}

func scanRequest(row interface{ Scan(...any) error }) (ProfileRequest, error) {
	var r ProfileRequest
	var device, decision, decisionReason, decidedBy, decidedAt, limitSnapshot sql.NullString
	var balance sql.NullInt64
	err := row.Scan(&r.RequestID, &r.AccountID, &r.OperationID, &r.RequestedProfileJSON, &r.Reason, &device,
		&balance, &limitSnapshot, &r.Status, &decision, &decisionReason, &decidedBy, &decidedAt, &r.CreatedAt, &r.Version)
	if err != nil {
		return ProfileRequest{}, err
	}
	if device.Valid {
		r.Device = device.String
	}
	if balance.Valid {
		v := balance.Int64
		r.BalanceSnapshotMinor = &v
	}
	r.LimitSnapshotJSON = limitSnapshot.String
	r.Decision, r.DecisionReason, r.DecidedBy, r.DecidedAt = decision.String, decisionReason.String, decidedBy.String, decidedAt.String
	return r, nil
}

func (s *Store) CreateRequest(ctx context.Context, req ProfileRequest) (ProfileRequest, bool, error) {
	if !valid(req.AccountID) || !valid(req.OperationID) || !valid(req.RequestedProfileJSON) || !valid(req.Reason) {
		return ProfileRequest{}, false, ErrInvalid
	}
	now := normalizeNow(req.Now)
	requestID := req.RequestID
	if requestID == "" {
		id, err := uuid.NewRandom()
		if err != nil {
			return ProfileRequest{}, false, err
		}
		requestID = id.String()
	}
	var out ProfileRequest
	var created bool
	err := s.withImmediate(ctx, func(conn *sql.Conn) error {
		existing, err := scanRequest(conn.QueryRowContext(ctx, `SELECT request_id,account_id,operation_id,requested_profile_json,reason,device,balance_snapshot_minor,limit_snapshot_json,status,decision,decision_reason,decided_by,decided_at,created_at,version FROM profile_requests WHERE operation_id=?`, req.OperationID))
		if err == nil {
			if existing.AccountID != req.AccountID || existing.RequestedProfileJSON != req.RequestedProfileJSON || existing.Reason != req.Reason || existing.Device != req.Device {
				return ErrOperationConflict
			}
			out, created = existing, false
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO profile_requests(request_id,account_id,operation_id,requested_profile_json,reason,device,balance_snapshot_minor,limit_snapshot_json,status,created_at,version)
 VALUES(?,?,?,?,?,?,?,?,?,?,1)`, requestID, req.AccountID, req.OperationID, req.RequestedProfileJSON, req.Reason,
			nullString(req.Device), nullableInt(req.BalanceSnapshotMinor), nullString(req.LimitSnapshotJSON), "pending", fmtTime(now))
		if err != nil {
			return err
		}
		out = req
		out.RequestID, out.Status, out.CreatedAt, out.Version = requestID, "pending", fmtTime(now), 1
		created = true
		return nil
	})
	return out, created, err
}

func nullableInt(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func (s *Store) GetRequest(ctx context.Context, requestID string) (ProfileRequest, error) {
	if !valid(requestID) {
		return ProfileRequest{}, ErrInvalid
	}
	r, err := scanRequest(s.db.QueryRowContext(ctx, `SELECT request_id,account_id,operation_id,requested_profile_json,reason,device,balance_snapshot_minor,limit_snapshot_json,status,decision,decision_reason,decided_by,decided_at,created_at,version FROM profile_requests WHERE request_id=?`, requestID))
	if errors.Is(err, sql.ErrNoRows) {
		return ProfileRequest{}, ErrNotFound
	}
	return r, err
}

// DecideRequest decides a pending request. Repeating the same decision is
// idempotent; a different decision on a decided request conflicts. A one_time
// decision creates a grant valid for 7 days or until first use.
func (s *Store) DecideRequest(ctx context.Context, requestID string, req DecideRequest) (ProfileRequest, *Grant, error) {
	if !valid(requestID) || !valid(req.DecidedBy) || !valid(req.Reason) {
		return ProfileRequest{}, nil, ErrInvalid
	}
	switch req.Decision {
	case "one_time", "increase_limit", "reject":
	default:
		return ProfileRequest{}, nil, ErrInvalid
	}
	if req.Decision == "increase_limit" && !req.Unlimited && req.NewLimit < 0 {
		return ProfileRequest{}, nil, ErrInvalid
	}
	now := normalizeNow(req.Now)
	var out ProfileRequest
	var grant *Grant
	err := s.withImmediate(ctx, func(conn *sql.Conn) error {
		current, err := scanRequest(conn.QueryRowContext(ctx, `SELECT request_id,account_id,operation_id,requested_profile_json,reason,device,balance_snapshot_minor,limit_snapshot_json,status,decision,decision_reason,decided_by,decided_at,created_at,version FROM profile_requests WHERE request_id=?`, requestID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if current.Status != "pending" {
			if current.Decision != req.Decision || current.DecidedBy != req.DecidedBy {
				return ErrRequestDecided
			}
			out = current
			if req.Decision == "one_time" {
				g, err := scanGrant(conn.QueryRowContext(ctx, `SELECT grant_id,request_id,account_id,expires_at,used_at,used_operation_id,created_at FROM request_grants WHERE request_id=? ORDER BY created_at LIMIT 1`, requestID))
				if err != nil {
					return err
				}
				grant = &g
			}
			return nil
		}
		if req.ExpectedVersion > 0 && current.Version != req.ExpectedVersion {
			return ErrVersionConflict
		}
		status := "rejected"
		if req.Decision != "reject" {
			status = "approved"
		}
		if _, err := conn.ExecContext(ctx, `UPDATE profile_requests SET status=?,decision=?,decision_reason=?,decided_by=?,decided_at=?,version=version+1 WHERE request_id=?`,
			status, req.Decision, req.Reason, req.DecidedBy, fmtTime(now), requestID); err != nil {
			return err
		}
		current.Status, current.Decision, current.DecisionReason, current.DecidedBy, current.DecidedAt = status, req.Decision, req.Reason, req.DecidedBy, fmtTime(now)
		current.Version++
		switch req.Decision {
		case "one_time":
			grantID, err := uuid.NewRandom()
			if err != nil {
				return err
			}
			expires := fmtTime(now.Add(GrantTTL))
			if _, err := conn.ExecContext(ctx, `INSERT INTO request_grants(grant_id,request_id,account_id,expires_at,created_at) VALUES(?,?,?,?,?)`,
				grantID.String(), requestID, current.AccountID, expires, fmtTime(now)); err != nil {
				return err
			}
			g := Grant{GrantID: grantID.String(), RequestID: requestID, AccountID: current.AccountID, ExpiresAt: expires, CreatedAt: fmtTime(now)}
			grant = &g
		case "increase_limit":
			limit, err := scanLimit(conn.QueryRowContext(ctx, `SELECT account_id,limit_count,unlimited,role_policy_version,version,updated_at,updated_by FROM account_limits WHERE account_id=?`, current.AccountID))
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			var count any = req.NewLimit
			if req.Unlimited {
				count = nil
			}
			if _, err := conn.ExecContext(ctx, `UPDATE account_limits SET limit_count=?,unlimited=?,version=version+1,updated_at=?,updated_by=? WHERE account_id=? AND version=?`,
				count, boolInt(req.Unlimited), fmtTime(now), req.DecidedBy, current.AccountID, limit.Version); err != nil {
				return err
			}
		}
		out = current
		return writeAudit(ctx, conn, req.OperationID, req.DecidedBy, "request.decide", requestID, "ok", map[string]any{
			"decision": req.Decision, "reason": req.Reason, "new_limit": req.NewLimit, "unlimited": req.Unlimited,
		}, now)
	})
	return out, grant, err
}

func scanGrant(row interface{ Scan(...any) error }) (Grant, error) {
	var g Grant
	var usedAt, usedOp sql.NullString
	err := row.Scan(&g.GrantID, &g.RequestID, &g.AccountID, &g.ExpiresAt, &usedAt, &usedOp, &g.CreatedAt)
	g.UsedAt, g.UsedOperationID = usedAt.String, usedOp.String
	return g, err
}

func (s *Store) GrantForRequest(ctx context.Context, requestID string) (Grant, error) {
	if !valid(requestID) {
		return Grant{}, ErrInvalid
	}
	g, err := scanGrant(s.db.QueryRowContext(ctx, `SELECT grant_id,request_id,account_id,expires_at,used_at,used_operation_id,created_at FROM request_grants WHERE request_id=? ORDER BY created_at LIMIT 1`, requestID))
	if errors.Is(err, sql.ErrNoRows) {
		return Grant{}, ErrNotFound
	}
	return g, err
}

// ConsumeGrant marks a grant used once. Repeating the same OperationID returns
// the existing grant without creating another profile; another operation fails.
func (s *Store) ConsumeGrant(ctx context.Context, grantID, operationID string, now time.Time) (Grant, bool, error) {
	if !valid(grantID) || !valid(operationID) {
		return Grant{}, false, ErrInvalid
	}
	now = normalizeNow(now)
	var out Grant
	var consumed bool
	err := s.withImmediate(ctx, func(conn *sql.Conn) error {
		g, err := scanGrant(conn.QueryRowContext(ctx, `SELECT grant_id,request_id,account_id,expires_at,used_at,used_operation_id,created_at FROM request_grants WHERE grant_id=?`, grantID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if g.UsedAt != "" {
			if g.UsedOperationID == operationID {
				out, consumed = g, false
				return nil
			}
			return ErrGrantUsed
		}
		expires, err := time.Parse(time.RFC3339, g.ExpiresAt)
		if err != nil {
			return err
		}
		if !now.Before(expires) {
			return ErrGrantExpired
		}
		if _, err := conn.ExecContext(ctx, `UPDATE request_grants SET used_at=?,used_operation_id=? WHERE grant_id=?`, fmtTime(now), operationID, grantID); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `UPDATE profile_requests SET status='applied',version=version+1 WHERE request_id=? AND status='approved'`, g.RequestID); err != nil {
			return err
		}
		g.UsedAt, g.UsedOperationID = fmtTime(now), operationID
		out, consumed = g, true
		return nil
	})
	return out, consumed, err
}
