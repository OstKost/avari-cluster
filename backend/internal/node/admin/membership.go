package admin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type MembershipInput struct {
	Subject        string `json:"subject"`
	Role           string `json:"role"`
	Status         string `json:"status"`
	NodeID         string `json:"node_id,omitempty"`
	Note           string `json:"note,omitempty"`
	ExpiresAt      int64  `json:"expires_at"`
	AuthorityEvent string `json:"authority_event"`
}

type MembershipView struct {
	NodeID         string `json:"node_id,omitempty"`
	ActorID        string `json:"actor_id,omitempty"`
	Subject        string `json:"subject"`
	Role           string `json:"role,omitempty"`
	Status         string `json:"status"`
	KeyFingerprint string `json:"key_fingerprint,omitempty"`
	Note           string `json:"note,omitempty"`
	Version        uint64 `json:"version,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
	ExpiresAt      string `json:"expires_at,omitempty"`
	LastSeen       string `json:"last_seen,omitempty"`
}

func DecodeMembershipPayload(raw []byte) (MembershipInput, error) {
	var in MembershipInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) == nil {
		return in, ErrInvalid
	}
	if stringsTrim(in.AuthorityEvent) != in.AuthorityEvent {
		return in, ErrInvalid
	}
	return in, nil
}

func stringsTrim(s string) string {
	// Keep tiny helper local to avoid importing strings in callers.
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\r' || s[start] == '\n') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\r' || s[end-1] == '\n') {
		end--
	}
	return s[start:end]
}

func (s *Store) ValidateMembershipInput(in MembershipInput, actorID string, expectedVersion uint64, now time.Time) error {
	if !ValidSubject(in.Subject) {
		return ErrInvalid
	}
	if in.NodeID != "" && (!ValidID(in.NodeID) || in.NodeID != in.Subject) {
		return ErrInvalid
	}
	if !validMembershipRole(in.Subject, in.NodeID, in.Role) || !validMembershipStatus(in.Status) {
		return ErrInvalid
	}
	if in.Note != "" && (len(in.Note) > 256 || containsControl(in.Note)) {
		return ErrInvalid
	}
	if in.ExpiresAt < 0 || in.ExpiresAt > 0 && in.ExpiresAt <= now.Unix() {
		return ErrInvalid
	}
	_ = expectedVersion
	return nil
}

func containsControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func membershipVersionTx(ctx context.Context, tx *sql.Tx, subject string) (uint64, bool, error) {
	var version uint64
	err := tx.QueryRowContext(ctx, "SELECT version FROM memberships WHERE subject=?", subject).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return version, err == nil, err
}

// HandleMembershipWrite validates and applies a membership mutation. Without
// a signed authority event it records a pending handoff; with one it verifies
// the signature and binding before changing state.
func (s *Store) HandleMembershipWrite(ctx context.Context, op Operation, in MembershipInput) error {
	if op.Status == StatusApplied {
		return nil
	}
	if err := s.ValidateMembershipInput(in, op.ActorID, op.ExpectedVersion, s.now()); err != nil {
		return err
	}
	event := MembershipEvent{}
	if in.AuthorityEvent != "" {
		verified, err := s.VerifyMembershipEvent(in.AuthorityEvent, s.now())
		if err != nil {
			return err
		}
		event = verified
		if err := s.eventMatchesMembership(verified, op, in); err != nil {
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, exists, err := membershipVersionTx(ctx, tx, in.Subject)
	if err != nil {
		return err
	}
	nextVersion := current + 1
	if exists {
		if op.ExpectedVersion != current {
			return ErrConflict
		}
	} else {
		if op.ExpectedVersion != 0 {
			return ErrConflict
		}
		nextVersion = 1
	}
	if in.AuthorityEvent == "" {
		handoff := map[string]any{
			"type": "membership", "authority_required": true,
			"signing_payload": MembershipEvent{
				Typ: MembershipEventType, Cluster: s.cluster, OperationID: op.OperationID, ActorID: op.ActorID,
				Subject: in.Subject, NodeID: in.NodeID, Version: nextVersion, Role: in.Role, Status: in.Status,
				Note: in.Note, ExpiresAt: in.ExpiresAt,
				IssuedAt: s.now().Unix(), Expires: s.now().Add(10 * time.Minute).Unix(),
			},
		}
		raw, _ := json.Marshal(map[string]any{"pending_authority": handoff})
		if _, err := tx.ExecContext(ctx, "UPDATE admin_operations SET result_json=?,updated_at=? WHERE operation_id=? AND status=?", string(raw), s.timestamp(), op.OperationID, StatusAccepted); err != nil {
			return err
		}
		if err := recordAuditTx(ctx, tx, s.now(), op.OperationID, op.ActorID, op.Action, in.Subject, "PendingAuthority", "authority signature required"); err != nil {
			return err
		}
		return tx.Commit()
	}
	if event.Version != nextVersion || event.IssuedAt == 0 {
		return ErrConflict
	}
	now := s.now()
	actorSubject := in.Subject
	if in.NodeID != "" {
		actorSubject = ""
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO memberships(subject,actor_id,node_id,role,status,note,expires_at,version,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(subject) DO UPDATE SET actor_id=excluded.actor_id,node_id=excluded.node_id,role=excluded.role,status=excluded.status,note=excluded.note,expires_at=excluded.expires_at,version=excluded.version,updated_at=excluded.updated_at`,
		in.Subject, actorSubject, in.NodeID, in.Role, in.Status, in.Note, in.ExpiresAt, nextVersion, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO membership_history(subject,version,action,event_jws,actor_id,at) VALUES(?,?,?,?,?,?)",
		in.Subject, nextVersion, in.Status, in.AuthorityEvent, op.ActorID, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := completeTx(ctx, tx, now, op, in.Subject, "", map[string]any{"subject": in.Subject, "version": nextVersion, "status": in.Status}); err != nil {
		return err
	}
	if in.Status == "Revoked" || in.Status == "Expired" {
		if err := rejectPendingByActorTx(ctx, tx, now, in.Subject, op.OperationID, "membership_"+in.Status); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) eventMatchesMembership(ev MembershipEvent, op Operation, in MembershipInput) error {
	if ev.Cluster != s.cluster || ev.OperationID != op.OperationID || ev.ActorID != op.ActorID ||
		ev.Subject != in.Subject || ev.NodeID != in.NodeID || ev.Role != in.Role || ev.Status != in.Status ||
		ev.Note != in.Note || ev.ExpiresAt != in.ExpiresAt {
		return ErrConflict
	}
	return nil
}

func completeTx(ctx context.Context, tx *sql.Tx, now time.Time, op Operation, target, detail string, result any) error {
	raw := "{}"
	if result != nil {
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		raw = string(data)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE admin_operations SET status=?,result_json=?,error='',updated_at=? WHERE operation_id=?", StatusApplied, raw, now.UTC().Format(time.RFC3339Nano), op.OperationID); err != nil {
		return err
	}
	return recordAuditTx(ctx, tx, now, op.OperationID, op.ActorID, op.Action, target, StatusApplied, detail)
}

func rejectPendingByActorTx(ctx context.Context, tx *sql.Tx, now time.Time, actorID, exceptOp, detail string) error {
	rows, err := tx.QueryContext(ctx, "SELECT operation_id,action,target_id FROM admin_operations WHERE actor_id=? AND status IN ('AcceptedLocally','Applying') AND operation_id<>?", actorID, exceptOp)
	if err != nil {
		return err
	}
	type row struct{ id, action, target string }
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.action, &r.target); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range list {
		if _, err := tx.ExecContext(ctx, "UPDATE admin_operations SET status=?,error=?,updated_at=? WHERE operation_id=?", StatusConflict, detail, now.UTC().Format(time.RFC3339Nano), r.id); err != nil {
			return err
		}
		if err := recordAuditTx(ctx, tx, now, r.id, actorID, r.action, r.target, StatusConflict, detail); err != nil {
			return err
		}
	}
	return nil
}

// MembershipRevoked reports whether an actor/node membership record exists and
// is in Revoked or Expired state. Absent records are not blocked here.
func (s *Store) MembershipRevoked(ctx context.Context, subject string) (bool, error) {
	if subject == "" {
		return false, ErrInvalid
	}
	var status string
	err := s.db.QueryRowContext(ctx, "SELECT status FROM memberships WHERE subject=?", subject).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return status == "Revoked" || status == "Expired", nil
}

func (s *Store) ListMemberships(ctx context.Context) ([]MembershipView, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT subject,actor_id,node_id,role,status,note,expires_at,version,updated_at FROM memberships ORDER BY subject`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bySubject := map[string]MembershipView{}
	for rows.Next() {
		var subject, actorID, nodeID, role, status, note, updatedAt string
		var expiresAt int64
		var version uint64
		if err := rows.Scan(&subject, &actorID, &nodeID, &role, &status, &note, &expiresAt, &version, &updatedAt); err != nil {
			return nil, err
		}
		v := MembershipView{Subject: subject, ActorID: actorID, NodeID: nodeID, Role: role, Status: status, Note: note, Version: version, UpdatedAt: updatedAt}
		if expiresAt > 0 {
			v.ExpiresAt = time.Unix(expiresAt, 0).UTC().Format(time.RFC3339)
		}
		bySubject[subject] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if s.registrar != nil {
		nodes, err := s.registrar.ListNodes(ctx)
		if err != nil {
			return nil, err
		}
		metaRoles := map[string]string{}
		if mrows, err := s.db.QueryContext(ctx, "SELECT node_id, role FROM nodes"); err == nil {
			for mrows.Next() {
				var id, role string
				if err := mrows.Scan(&id, &role); err == nil {
					metaRoles[id] = role
				}
			}
			mrows.Close()
		}
		for _, n := range nodes {
			id := n.NodeID
			if id == "" {
				id = n.Subject
			}
			if id == "" {
				continue
			}
			if existing, ok := bySubject[id]; ok {
				if existing.KeyFingerprint == "" {
					existing.KeyFingerprint = n.KeyFingerprint
				}
				bySubject[id] = existing
				continue
			}
			role := metaRoles[id]
			if role == "" {
				role = "node"
			}
			bySubject[id] = MembershipView{NodeID: id, Subject: id, Role: role, Status: n.Status, KeyFingerprint: n.KeyFingerprint}
		}
	}
	out := make([]MembershipView, 0, len(bySubject))
	for _, v := range bySubject {
		if v.NodeID != "" && v.KeyFingerprint == "" && s.registrar != nil {
			if v.Role == "" {
				v.Role = "node"
			}
		}
		out = append(out, v)
	}
	sortMemberships(out)
	return out, nil
}

func sortMemberships(list []MembershipView) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j].Subject < list[j-1].Subject; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// ApplyMembershipAuthorityEvent resolves a pending membership operation when
// an offline operator delivers its signed event.
func (s *Store) ApplyMembershipAuthorityEvent(ctx context.Context, token string) error {
	ev, err := s.VerifyMembershipEvent(token, s.now())
	if err != nil {
		return err
	}
	op, err := s.Operation(ctx, ev.OperationID)
	if err != nil {
		return err
	}
	if op.Action != "membership:write" {
		return ErrConflict
	}
	in, err := DecodeMembershipPayload(op.Payload)
	if err != nil {
		return err
	}
	in.AuthorityEvent = token
	if err := s.HandleMembershipWrite(ctx, op, in); err != nil {
		return err
	}
	return nil
}

// RejectPendingForGrant blocks pending admin operations that used a revoked
// grant or actor.
func (s *Store) RejectPendingForGrant(ctx context.Context, grantID, exceptOp, detail string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT operation_id,actor_id,action,target_id FROM admin_operations WHERE grant_id=? AND status IN ('AcceptedLocally','Applying') AND operation_id<>?", grantID, exceptOp)
	if err != nil {
		return err
	}
	type row struct{ id, actor, action, target string }
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.actor, &r.action, &r.target); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	now := s.now()
	for _, r := range list {
		if _, err := tx.ExecContext(ctx, "UPDATE admin_operations SET status=?,error=?,updated_at=? WHERE operation_id=?", StatusConflict, detail, now.UTC().Format(time.RFC3339Nano), r.id); err != nil {
			return err
		}
		if err := recordAuditTx(ctx, tx, now, r.id, r.actor, r.action, r.target, StatusConflict, detail); err != nil {
			return err
		}
	}
	return tx.Commit()
}

var _ = trust.ErrUnauthorized
