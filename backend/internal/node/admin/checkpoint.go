package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type Freshness interface {
	Challenge() string
	Accept(context.Context, string) error
	Status(context.Context) (bool, time.Time, int64, error)
}

type CheckpointInput struct {
	Checkpoint string `json:"checkpoint,omitempty"`
}

func DecodeCheckpointPayload(raw []byte) (CheckpointInput, error) {
	var in CheckpointInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) == nil {
		return in, ErrInvalid
	}
	if in.Checkpoint != stringsTrim(in.Checkpoint) {
		return in, ErrInvalid
	}
	return in, nil
}

func (s *Store) SetFreshness(f Freshness) { s.freshness = f }

func (s *Store) HandleCheckpoint(ctx context.Context, op Operation, in CheckpointInput) error {
	if op.Status == StatusApplied {
		return nil
	}
	if s.freshness == nil {
		return ErrUnavailable
	}
	if in.Checkpoint == "" {
		challenge := s.freshness.Challenge()
		if challenge == "" {
			return ErrUnavailable
		}
		return s.setPendingHandoff(ctx, op, map[string]any{
			"type": "trust:checkpoint", "authority_required": true,
			"node_id": s.nodeID, "cluster": s.cluster, "challenge": challenge,
			"delivery": "avari-membership checkpoint then POST /admin/v1/trust/checkpoint or /admin/v1/admin/events",
		})
	}
	if _, err := s.VerifyCheckpointToken(in.Checkpoint); err != nil {
		if errors.Is(err, trust.ErrUnauthorized) {
			return ErrForbidden
		}
		return ErrInvalid
	}
	if err := s.freshness.Accept(ctx, in.Checkpoint); err != nil {
		if errors.Is(err, trust.ErrStale) {
			return ErrConflict
		}
		return ErrForbidden
	}
	_, _, version, err := s.freshness.Status(ctx)
	if err != nil {
		return ErrConflict
	}
	return s.Complete(ctx, op.OperationID, "trust checkpoint accepted", map[string]any{"fresh": true, "checkpoint_version": version})
}

// OnCheckpointAccepted marks pending trust:checkpoint operations Applied once
// the operator mTLS endpoint accepted the matching signed checkpoint.
func (s *Store) OnCheckpointAccepted(ctx context.Context, token string) error {
	info, err := s.VerifyCheckpointToken(token)
	if err != nil {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT operation_id,action,actor_id,grant_id,owner_id,target_id,expected_version,status,payload_digest,payload_json,result_json,error,created_at,updated_at
		FROM admin_operations WHERE action='trust:checkpoint' AND status IN ('AcceptedLocally','Applying')`)
	if err != nil {
		return err
	}
	var list []Operation
	for rows.Next() {
		var op Operation
		var payload, result string
		if err := rows.Scan(&op.OperationID, &op.Action, &op.ActorID, &op.GrantID, &op.OwnerID, &op.TargetID, &op.ExpectedVersion, &op.Status, &op.PayloadDigest, &payload, &result, &op.Error, &op.CreatedAt, &op.UpdatedAt); err != nil {
			rows.Close()
			return err
		}
		op.Payload, op.Result = json.RawMessage(payload), json.RawMessage(result)
		list = append(list, op)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	version, _ := info.Count, int64(0)
	_ = version
	if s.freshness != nil {
		if _, _, v, err := s.freshness.Status(ctx); err == nil {
			version = v
		}
	}
	for _, op := range list {
		var result struct {
			PendingAuthority struct {
				Challenge string `json:"challenge"`
			} `json:"pending_authority"`
		}
		if json.Unmarshal(op.Result, &result) == nil && result.PendingAuthority.Challenge == info.Challenge {
			if err := s.Complete(ctx, op.OperationID, "trust checkpoint accepted", map[string]any{"fresh": true, "checkpoint_version": version}); err != nil {
				return err
			}
		}
	}
	return nil
}
