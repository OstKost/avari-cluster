package admin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type GrantIssueInput struct {
	ActorID   string `json:"actor_id"`
	Action    string `json:"action"`
	Role      string `json:"role"`
	OwnerID   string `json:"owner_id,omitempty"`
	ProfileID string `json:"profile_id,omitempty"`
	NotAfter  int64  `json:"not_after,omitempty"`
	TTL       int64  `json:"ttl_seconds,omitempty"`
	GrantID   string `json:"grant_id,omitempty"`
	Grant     string `json:"grant,omitempty"`
	Event     string `json:"event,omitempty"`
}

type GrantRevokeInput struct {
	GrantID string `json:"grant_id"`
	Event   string `json:"event,omitempty"`
}

func DecodeGrantIssuePayload(raw []byte) (GrantIssueInput, error) {
	var in GrantIssueInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) == nil {
		return in, ErrInvalid
	}
	if in.Grant != strings.TrimSpace(in.Grant) || in.Event != strings.TrimSpace(in.Event) {
		return in, ErrInvalid
	}
	return in, nil
}

func DecodeGrantRevokePayload(raw []byte) (GrantRevokeInput, error) {
	var in GrantRevokeInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) == nil {
		return in, ErrInvalid
	}
	if in.Event != strings.TrimSpace(in.Event) {
		return in, ErrInvalid
	}
	return in, nil
}

const maxGrantTTL = 30 * 24 * time.Hour

func (s *Store) normalizeGrantIssue(op Operation, in *GrantIssueInput) error {
	if !ValidSubject(in.ActorID) || !trust.ValidGrantAction(in.Action) || !trust.GrantRoleAllows(in.Role, in.Action) {
		return ErrInvalid
	}
	// Never let a session mint administrative grants for itself.
	if in.ActorID == op.ActorID && (in.Role == "web-admin" || in.Role == "desktop-admin") {
		return ErrForbidden
	}
	if in.OwnerID == "" {
		in.OwnerID = "*"
	}
	if in.OwnerID != "*" && !ValidID(in.OwnerID) {
		return ErrInvalid
	}
	if in.ProfileID == "" {
		in.ProfileID = "*"
	}
	if in.ProfileID != "*" && !ValidSubject(in.ProfileID) {
		return ErrInvalid
	}
	if in.GrantID == "" {
		in.GrantID = uniqueID("grant-", op.OperationID)
	} else if !ValidID(in.GrantID) {
		return ErrInvalid
	}
	now := s.now()
	if in.TTL < 0 || in.TTL > int64(maxGrantTTL/time.Second) {
		return ErrInvalid
	}
	var notAfter int64
	switch {
	case in.NotAfter != 0 && in.TTL != 0:
		if in.NotAfter != now.Unix()+in.TTL {
			return ErrInvalid
		}
		notAfter = in.NotAfter
	case in.NotAfter != 0:
		notAfter = in.NotAfter
	case in.TTL != 0:
		notAfter = now.Unix() + in.TTL
	default:
		notAfter = now.Add(24 * time.Hour).Unix()
	}
	if notAfter <= now.Unix() || notAfter-now.Unix() > int64(maxGrantTTL/time.Second) {
		return ErrInvalid
	}
	in.NotAfter = notAfter
	in.TTL = 0
	return nil
}

// PrepareGrantIssue validates and normalizes a grant issue request before the
// operation row is created, returning the stable target grant ID.
func (s *Store) PrepareGrantIssue(opID, actorID, ownerID string, expectedVersion uint64, in *GrantIssueInput) (string, error) {
	if !ValidID(opID) || !ValidID(actorID) || !ValidID(ownerID) || expectedVersion != 0 {
		return "", ErrInvalid
	}
	op := Operation{OperationID: opID, ActorID: actorID, OwnerID: ownerID, Action: "grant:issue"}
	if err := s.normalizeGrantIssue(op, in); err != nil {
		return "", err
	}
	return in.GrantID, nil
}

func (s *Store) grantMatchesInput(g trust.GrantV3, in GrantIssueInput) bool {
	return g.Cluster == s.cluster && g.GrantID == in.GrantID && g.ActorID == in.ActorID &&
		g.Action == in.Action && g.Role == in.Role && g.OwnerID == in.OwnerID &&
		g.ProfileID == in.ProfileID && g.NotAfter == in.NotAfter && g.NotBefore > 0 && g.NotBefore <= s.now().Unix()
}

func (s *Store) HandleGrantIssue(ctx context.Context, op Operation, in GrantIssueInput) error {
	if op.Status == StatusApplied {
		return nil
	}
	if err := s.normalizeGrantIssue(op, &in); err != nil {
		return err
	}
	if op.TargetID != in.GrantID {
		return ErrConflict
	}
	if (in.Grant == "") != (in.Event == "") {
		return ErrInvalid
	}
	if in.Event != "" {
		info, err := s.ParseGrantEvent(in.Event)
		if err != nil {
			return err
		}
		if info.Action != "issue" || info.Version != 1 || info.GrantID != in.GrantID || info.GrantToken != in.Grant || !s.grantMatchesInput(info.Grant, in) {
			return ErrConflict
		}
		if s.registrar == nil {
			return ErrUnavailable
		}
		if existingGrant, existingEvent, existingRevoked, err := s.registrar.GrantRecord(ctx, in.GrantID); err == nil {
			if existingGrant == in.Grant && !existingRevoked && existingEvent != "" {
				return s.Complete(ctx, op.OperationID, "grant issued", map[string]any{"grant_id": in.GrantID, "grant": in.Grant, "event": existingEvent})
			}
			return ErrConflict
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := s.registrar.ApplyGrantEvent(ctx, in.Event); err != nil {
			if errors.Is(err, trust.ErrGrantEventConflict) || errors.Is(err, trust.ErrMissingGrantEvent) {
				return ErrConflict
			}
			if errors.Is(err, trust.ErrUnauthorized) {
				return ErrForbidden
			}
			return err
		}
		return s.Complete(ctx, op.OperationID, "grant issued", map[string]any{"grant_id": in.GrantID, "grant": in.Grant, "event": in.Event})
	}
	handoff := map[string]any{
		"type": "grant:issue", "authority_required": true,
		"signing_request": map[string]any{
			"grant_id": in.GrantID, "actor_id": in.ActorID, "action": in.Action, "role": in.Role,
			"owner_id": in.OwnerID, "profile_id": in.ProfileID, "not_after": in.NotAfter,
		},
		"delivery": "POST /admin/v1/admin/events with the authority-signed avari-grant-event-v1",
	}
	if err := s.setPendingHandoff(ctx, op, handoff); err != nil {
		return err
	}
	return nil
}

func (s *Store) setPendingHandoff(ctx context.Context, op Operation, handoff map[string]any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	raw, _ := json.Marshal(map[string]any{"pending_authority": handoff})
	if _, err := tx.ExecContext(ctx, "UPDATE admin_operations SET result_json=?,updated_at=? WHERE operation_id=? AND status=?", string(raw), s.timestamp(), op.OperationID, StatusAccepted); err != nil {
		return err
	}
	if err := recordAuditTx(ctx, tx, s.now(), op.OperationID, op.ActorID, op.Action, op.TargetID, "PendingAuthority", "authority signature required"); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) HandleGrantRevoke(ctx context.Context, op Operation, in GrantRevokeInput) error {
	if op.Status == StatusApplied {
		return nil
	}
	if !ValidID(in.GrantID) || op.TargetID != in.GrantID || (in.Event != "" && strings.TrimSpace(in.Event) != in.Event) {
		return ErrInvalid
	}
	if s.registrar == nil {
		return ErrUnavailable
	}
	grantToken, existingEvent, revoked, err := s.registrar.GrantRecord(ctx, in.GrantID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if revoked {
		if in.Event != "" && in.Event == existingEvent {
			if err := s.Complete(ctx, op.OperationID, "grant revoked", map[string]any{"grant_id": in.GrantID, "revoked": true}); err != nil {
				return err
			}
			return s.RejectPendingForGrant(ctx, in.GrantID, op.OperationID, "grant_revoked")
		}
		return ErrConflict
	}
	if in.Event == "" {
		handoff := map[string]any{
			"type": "grant:revoke", "authority_required": true, "grant_id": in.GrantID,
			"delivery": "POST /admin/v1/admin/events with the authority-signed avari-grant-event-v1 (version 2 revoke)",
		}
		return s.setPendingHandoff(ctx, op, handoff)
	}
	info, err := s.ParseGrantEvent(in.Event)
	if err != nil {
		return err
	}
	if info.Action != "revoke" || info.Version != 2 || info.GrantID != in.GrantID || info.GrantToken != grantToken {
		return ErrConflict
	}
	if err := s.registrar.ApplyGrantEvent(ctx, in.Event); err != nil {
		if errors.Is(err, trust.ErrGrantEventConflict) || errors.Is(err, trust.ErrMissingGrantEvent) {
			return ErrConflict
		}
		if errors.Is(err, trust.ErrUnauthorized) {
			return ErrForbidden
		}
		return err
	}
	if err := s.Complete(ctx, op.OperationID, "grant revoked", map[string]any{"grant_id": in.GrantID, "revoked": true}); err != nil {
		return err
	}
	return s.RejectPendingForGrant(ctx, in.GrantID, op.OperationID, "grant_revoked")
}

// OnGrantAuthorityEvent resolves a pending grant operation when an authority
// signed avari-grant-event-v1 is delivered (inline or via operator mTLS).
func (s *Store) OnGrantAuthorityEvent(ctx context.Context, token string) error {
	info, err := s.ParseGrantEvent(token)
	if err != nil {
		return err
	}
	if s.registrar == nil {
		return ErrUnavailable
	}
	var pending Operation
	var found bool
	rows, err := s.db.QueryContext(ctx, "SELECT operation_id,action,actor_id,grant_id,owner_id,target_id,expected_version,status,payload_digest,payload_json,result_json,error,created_at,updated_at FROM admin_operations WHERE target_id=? AND status IN ('AcceptedLocally','Applying')", info.GrantID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var op Operation
		var payload, result string
		if err := rows.Scan(&op.OperationID, &op.Action, &op.ActorID, &op.GrantID, &op.OwnerID, &op.TargetID, &op.ExpectedVersion, &op.Status, &op.PayloadDigest, &payload, &result, &op.Error, &op.CreatedAt, &op.UpdatedAt); err != nil {
			rows.Close()
			return err
		}
		op.Payload, op.Result = json.RawMessage(payload), json.RawMessage(result)
		wantAction := "grant:issue"
		if info.Action == "revoke" {
			wantAction = "grant:revoke"
		}
		if op.Action == wantAction {
			pending, found = op, true
			break
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		// Direct operator grant events keep existing semantics.
		if _, _, _, err := s.registrar.GrantRecord(ctx, info.GrantID); errors.Is(err, sql.ErrNoRows) {
			if err := s.registrar.ApplyGrantEvent(ctx, token); err != nil {
				return err
			}
			return nil
		}
		return nil
	}
	if found && info.Action == "revoke" {
		// A crash after registry apply and before completion is resolved here.
		// The pending payload is not needed to reject; the event is already
		// verified against the current grant below.
	}
	if info.Action == "issue" {
		in, err := DecodeGrantIssuePayload(pending.Payload)
		if err != nil {
			return err
		}
		in.Grant, in.Event = info.GrantToken, token
		return s.HandleGrantIssue(ctx, pending, in)
	}
	in, err := DecodeGrantRevokePayload(pending.Payload)
	if err != nil {
		return err
	}
	in.Event = token
	return s.HandleGrantRevoke(ctx, pending, in)
}
