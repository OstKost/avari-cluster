package admin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type LimitInput struct {
	Role     string `json:"role,omitempty"`
	UserID   string `json:"user_id,omitempty"`
	LimitKey string `json:"limit_key"`
	Value    *int64 `json:"value"`
}

type LimitView struct {
	SubjectType string `json:"subject_type"`
	Subject     string `json:"subject"`
	Role        string `json:"role,omitempty"`
	UserID      string `json:"user_id,omitempty"`
	LimitKey    string `json:"limit_key"`
	Value       int64  `json:"value"`
	Version     uint64 `json:"version"`
	UpdatedAt   string `json:"updated_at"`
}

func DecodeLimitPayload(raw []byte) (LimitInput, error) {
	var in LimitInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) == nil {
		return in, ErrInvalid
	}
	return in, nil
}

func validLimitKey(key string) bool {
	switch key {
	case "profiles", "keys", "requests":
		return true
	}
	return false
}

func validLimitRole(role string) bool {
	switch role {
	case "standard", "premium", "exclusive", "test",
		"admin", "user", "operator":
		return true
	}
	return false
}

func (s *Store) ValidateLimitInput(in LimitInput) (subjectType, subject string, err error) {
	if in.Value == nil || *in.Value < 0 || *in.Value > 1_000_000 || !validLimitKey(in.LimitKey) {
		return "", "", ErrInvalid
	}
	if (in.Role == "") == (in.UserID == "") {
		return "", "", ErrInvalid
	}
	if in.Role != "" {
		if !validLimitRole(in.Role) || in.UserID != "" {
			return "", "", ErrInvalid
		}
		return "role", in.Role, nil
	}
	if !ValidSubject(in.UserID) {
		return "", "", ErrInvalid
	}
	return "user", in.UserID, nil
}

// LimitTarget derives the stable operation target for a limit mutation.
func (s *Store) LimitTarget(in LimitInput) (string, error) {
	kind, subject, err := s.ValidateLimitInput(in)
	if err != nil {
		return "", err
	}
	return kind + ":" + subject + ":" + in.LimitKey, nil
}

func (s *Store) HandleLimitWrite(ctx context.Context, op Operation, in LimitInput) error {
	if op.Status == StatusApplied {
		return nil
	}
	kind, subject, err := s.ValidateLimitInput(in)
	if err != nil {
		return err
	}
	expectedTarget := kind + ":" + subject + ":" + in.LimitKey
	if op.TargetID != expectedTarget {
		return ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current uint64
	var exists bool
	err = tx.QueryRowContext(ctx, "SELECT version FROM limits WHERE subject_type=? AND subject=? AND limit_key=?", kind, subject, in.LimitKey).Scan(&current)
	if err == nil {
		exists = true
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	next := uint64(1)
	if exists {
		if op.ExpectedVersion != current {
			return ErrConflict
		}
		next = current + 1
	} else if op.ExpectedVersion != 0 {
		return ErrConflict
	}
	now := s.now()
	_, err = tx.ExecContext(ctx, `INSERT INTO limits(subject_type,subject,limit_key,value,version,updated_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(subject_type,subject,limit_key) DO UPDATE SET value=excluded.value,version=excluded.version,updated_at=excluded.updated_at`,
		kind, subject, in.LimitKey, *in.Value, next, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	if err := completeTx(ctx, tx, now, op, expectedTarget, fmt.Sprintf("limit %s=%d", in.LimitKey, *in.Value), map[string]any{
		"subject_type": kind, "subject": subject, "limit_key": in.LimitKey, "value": *in.Value, "version": next,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListLimits(ctx context.Context) ([]LimitView, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT subject_type,subject,limit_key,value,version,updated_at FROM limits ORDER BY subject_type,subject,limit_key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LimitView{}
	for rows.Next() {
		var v LimitView
		if err := rows.Scan(&v.SubjectType, &v.Subject, &v.LimitKey, &v.Value, &v.Version, &v.UpdatedAt); err != nil {
			return nil, err
		}
		if v.SubjectType == "role" {
			v.Role = v.Subject
		} else {
			v.UserID = v.Subject
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) ListLimitsFor(ctx context.Context, actorID, role string) ([]LimitView, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT subject_type,subject,limit_key,value,version,updated_at FROM limits
		WHERE (subject_type='user' AND subject=?) OR (subject_type='role' AND subject=?)
		ORDER BY subject_type,limit_key`, actorID, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LimitView{}
	for rows.Next() {
		var v LimitView
		if err := rows.Scan(&v.SubjectType, &v.Subject, &v.LimitKey, &v.Value, &v.Version, &v.UpdatedAt); err != nil {
			return nil, err
		}
		if v.SubjectType == "role" {
			v.Role = v.Subject
		} else {
			v.UserID = v.Subject
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// FlexibleProfileLimit returns the effective profile count limit for a user
// and role. Both `profiles` and `keys` are enforced as profile-count bounds;
// the lowest configured bound wins so a personal limit can only narrow a role
// limit, never widen it.
func (s *Store) FlexibleProfileLimit(ctx context.Context, userID, role string) (int64, bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT value FROM limits
		WHERE limit_key IN ('profiles','keys') AND ((subject_type='user' AND subject=?) OR (subject_type='role' AND subject=?))`, userID, role)
	if err != nil {
		return 0, false, err
	}
	defer rows.Close()
	var limit int64
	found := false
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return 0, false, err
		}
		if !found || v < limit {
			limit, found = v, true
		}
	}
	return limit, found, rows.Err()
}
