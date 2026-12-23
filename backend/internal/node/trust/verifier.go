// Package trust contains an experimental signed-command verifier.
// The wire format remains a proposal until the Security ADR is accepted.
package trust

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/protocols"
	jose "github.com/go-jose/go-jose/v4"
)

var ErrUnauthorized = errors.New("signed command is not authorized")

// Registry binds a grant ID to the exact authority-signed grant and its current
// revocation state. Unknown grants and unavailable trust must fail closed.
type Registry interface {
	GrantActive(context.Context, string, string, string) (bool, error)
}

type Verifier struct {
	cluster  string
	root     ed25519.PublicKey
	registry Registry
	now      func() time.Time
}

func New(cluster string, root ed25519.PublicKey, registry Registry, now func() time.Time) (*Verifier, error) {
	if cluster == "" || len(root) != ed25519.PublicKeySize || registry == nil || now == nil {
		return nil, ErrUnauthorized
	}
	return &Verifier{cluster: cluster, root: append(ed25519.PublicKey(nil), root...), registry: registry, now: now}, nil
}

// Verify checks two compact JWS objects, one for an authority grant and one
// for the initiator's command. Each payload is a fixed-length JSON array, so
// there are no duplicate object keys or cross-implementation canonicalization.
func (v *Verifier) Verify(ctx context.Context, cmd profiles.Command, envelope []byte) error {
	_, err := v.VerifyActor(ctx, cmd, envelope)
	return err
}

// VerifyActor returns the SHA-256 fingerprint of the verified initiating
// subject only after checking both signatures, scope, validity, v2 role and
// current registry, revocation and freshness state.
func (v *Verifier) VerifyActor(ctx context.Context, cmd profiles.Command, envelope []byte) ([32]byte, error) {
	if err := ctx.Err(); err != nil {
		return [32]byte{}, err
	}
	if cmd.Validate() != nil {
		return [32]byte{}, ErrUnauthorized
	}
	return v.verifyScoped(ctx, cmd, envelope)
}

// VerifyExport authenticates a challenge without admitting a durable mutation.
// The caller owns challenge expiration and single-use enforcement.
func (v *Verifier) VerifyExport(ctx context.Context, owner, profile, nonce string, version uint64, envelope []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if owner == "" || profile == "" || nonce == "" || version == 0 {
		return ErrUnauthorized
	}
	_, err := v.verifyScoped(ctx, profiles.Command{OwnerID: owner, ProfileID: profile, OperationID: nonce, ExpectedVersion: version, Kind: "export"}, envelope)
	return err
}

func (v *Verifier) verifyScoped(ctx context.Context, cmd profiles.Command, envelope []byte) ([32]byte, error) {
	if len(envelope) == 0 || len(envelope) > 65536 {
		return [32]byte{}, ErrUnauthorized
	}
	var tokens []string
	if json.Unmarshal(envelope, &tokens) != nil || (len(tokens) != 2 && len(tokens) != 3) || tokens[0] == "" || tokens[1] == "" {
		return [32]byte{}, ErrUnauthorized
	}
	if len(tokens) == 3 {
		return v.verifySessionScoped(ctx, cmd, tokens)
	}
	grant, err := parseGrant(tokens[0], v.root, false)
	if err != nil {
		return [32]byte{}, ErrUnauthorized
	}
	cluster, grantID := grant.cluster, grant.id
	kind, critical := strings.CutPrefix(grant.action, "critical:")
	if (cmd.Kind == "export" || cmd.Kind == profiles.Rotate) && !critical {
		return [32]byte{}, ErrUnauthorized
	}
	if cluster != v.cluster || grant.owner != cmd.OwnerID || grant.profile != cmd.ProfileID || kind != string(cmd.Kind) {
		return [32]byte{}, ErrUnauthorized
	}
	commandBytes, err := verifyJWS(tokens[1], "avari-command-v1", grant.subject)
	if err != nil {
		return [32]byte{}, ErrUnauthorized
	}
	fields, ok := array(commandBytes, 9)
	if !ok {
		return [32]byte{}, ErrUnauthorized
	}
	var commandType, commandCluster, commandGrant string
	var signed profiles.Command
	if !decode(fields[0], &commandType) || !decode(fields[1], &commandCluster) || !decode(fields[2], &commandGrant) || !decode(fields[3], &signed.OperationID) || !decode(fields[4], &signed.ProfileID) || !decode(fields[5], &signed.OwnerID) || !decode(fields[6], &signed.Protocol) || !decode(fields[7], &signed.ExpectedVersion) || !decode(fields[8], &signed.Kind) {
		return [32]byte{}, ErrUnauthorized
	}
	if commandType != "avari-command-v1" || commandCluster != v.cluster || commandGrant != grantID || signed != cmd {
		return [32]byte{}, ErrUnauthorized
	}
	// Even an expired grant may have a durable revocation. Never infer
	// revocation from time, a missing grant or failed registry access.
	if registry, ok := v.registry.(interface {
		grantRevoked(context.Context, string, string, string) (bool, error)
	}); ok {
		revoked, err := registry.grantRevoked(ctx, cluster, grantID, tokens[0])
		if err != nil {
			return [32]byte{}, err
		}
		if revoked {
			return [32]byte{}, errors.Join(ErrUnauthorized, profiles.ErrGrantRevoked)
		}
	}
	if critical {
		guard, ok := v.registry.(interface {
			CheckCritical(context.Context, string, string, string) error
		})
		if !ok {
			return [32]byte{}, ErrUnauthorized
		}
		if err := guard.CheckCritical(ctx, cluster, grantID, tokens[0]); err != nil {
			return [32]byte{}, err
		}

	} else {
		active, err := v.registry.GrantActive(ctx, cluster, grantID, tokens[0])
		if err != nil {
			return [32]byte{}, err
		}
		if !active {
			return [32]byte{}, ErrUnauthorized
		}
	}
	now := v.now().Unix()
	if now < grant.start || now >= grant.end {
		return [32]byte{}, ErrUnauthorized
	}
	if err := ctx.Err(); err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(grant.subject), nil
}

func verifyJWS(compact, typ string, key ed25519.PublicKey) ([]byte, error) {
	signed, err := jose.ParseSignedCompact(compact, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(signed.Signatures) != 1 {
		return nil, ErrUnauthorized
	}
	header := signed.Signatures[0].Protected
	if header.ExtraHeaders[jose.HeaderType] != typ || header.KeyID != "" || header.JSONWebKey != nil || header.Nonce != "" || len(header.ExtraHeaders) != 1 {
		return nil, ErrUnauthorized
	}
	return signed.Verify(key)
}

func array(data []byte, length int) ([]json.RawMessage, bool) {
	var values []json.RawMessage
	if json.Unmarshal(data, &values) != nil || len(values) != length {
		return nil, false
	}
	return values, true
}

func decode(data json.RawMessage, value any) bool {
	return string(data) != "null" && json.Unmarshal(data, value) == nil
}

// ConfirmRevoked rechecks the original command and the locally replicated
// authority event. A remote statement alone cannot terminate the operation.
func (r *SignedRegistry) ConfirmRevoked(ctx context.Context, cmd profiles.Command, envelope []byte) bool {
	v := Verifier{cluster: r.cluster, root: r.root, registry: r, now: time.Now}
	return errors.Is(v.Verify(ctx, cmd, envelope), profiles.ErrGrantRevoked)
}

func (r *SignedRegistry) grantRevoked(ctx context.Context, cluster, id, token string) (bool, error) {
	if r.cluster != cluster {
		return false, ErrUnauthorized
	}
	var revoked bool
	err := r.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM grants WHERE grant_id=? AND grant_jws=? AND revoked=1)", id, token).Scan(&revoked)
	return revoked, err
}

func (f *Freshness) grantRevoked(ctx context.Context, cluster, id, token string) (bool, error) {
	return f.registry.grantRevoked(ctx, cluster, id, token)
}

func (v *Verifier) verifySessionScoped(ctx context.Context, cmd profiles.Command, tokens []string) ([32]byte, error) {
	if tokens[2] == "" || len(tokens[2]) > 65536 {
		return [32]byte{}, ErrUnauthorized
	}
	g, err := ParseGrantV3(tokens[0], v.root, v.cluster)
	if err != nil {
		return [32]byte{}, ErrUnauthorized
	}
	dec := json.NewDecoder(strings.NewReader(tokens[1]))
	dec.DisallowUnknownFields()
	var sc SessionCommand
	if dec.Decode(&sc) != nil || dec.Decode(new(any)) == nil {
		return [32]byte{}, ErrUnauthorized
	}
	sum := sha256.Sum256([]byte(tokens[2]))
	if hex.EncodeToString(sum[:]) != sc.PayloadSHA256 {
		return [32]byte{}, ErrUnauthorized
	}
	if sc.OperationID != cmd.OperationID || sc.OwnerID != cmd.OwnerID || sc.ProfileID != cmd.ProfileID || sc.ExpectedVersion != cmd.ExpectedVersion {
		return [32]byte{}, ErrUnauthorized
	}
	switch cmd.Kind {
	case profiles.Create:
		if sc.Action != "create" && sc.Action != "critical:create" && sc.Action != "self:profile:create" {
			return [32]byte{}, ErrUnauthorized
		}
		var payload struct {
			Protocol  string `json:"protocol"`
			Name      string `json:"name"`
			Route     string `json:"route"`
			OwnerID   string `json:"owner_id"`
			UserID    string `json:"user_id"`
			ProfileID string `json:"profile_id"`
			ServerID  string `json:"server_id"`
		}
		pd := json.NewDecoder(strings.NewReader(tokens[2]))
		pd.DisallowUnknownFields()
		if pd.Decode(&payload) != nil || pd.Decode(new(any)) == nil || payload.Protocol == "" || payload.Protocol != cmd.Protocol {
			canonical, ok := protocols.Canonical(payload.Protocol)
			if !ok || canonical != cmd.Protocol {
				return [32]byte{}, ErrUnauthorized
			}
		}
		if payload.OwnerID != "" && payload.OwnerID != cmd.OwnerID || payload.ProfileID != "" && payload.ProfileID != cmd.ProfileID || payload.Name != cmd.Name || payload.Route != cmd.Route || payload.ServerID != cmd.ServerID {
			return [32]byte{}, ErrUnauthorized
		}
		if sc.Action == "self:profile:create" {
			if cmd.UserID != sc.ActorID || payload.UserID != "" && payload.UserID != sc.ActorID {
				return [32]byte{}, ErrUnauthorized
			}
		} else if payload.UserID != cmd.UserID {
			return [32]byte{}, ErrUnauthorized
		}
	case profiles.Revoke:
		if sc.Action != "revoke" && sc.Action != "critical:revoke" {
			return [32]byte{}, ErrUnauthorized
		}
	case profiles.Rotate:
		if sc.Action != "critical:rotate" && sc.Action != "rotate" {
			return [32]byte{}, ErrUnauthorized
		}
	case profiles.Block, profiles.Unblock:
		wantAction, wantAccess := "block", "blocked"
		if cmd.Kind == profiles.Unblock {
			wantAction, wantAccess = "unblock", "active"
		}
		if sc.Action != wantAction {
			return [32]byte{}, ErrUnauthorized
		}
		var payload struct {
			ProfileID string `json:"profile_id,omitempty"`
			Access    string `json:"access"`
		}
		pd := json.NewDecoder(strings.NewReader(tokens[2]))
		pd.DisallowUnknownFields()
		if pd.Decode(&payload) != nil || pd.Decode(new(any)) == nil || payload.Access != wantAccess || payload.ProfileID != "" && payload.ProfileID != cmd.ProfileID {
			return [32]byte{}, ErrUnauthorized
		}
	case "export":
		if sc.Action != "critical:export" && sc.Action != "self:profile:export" {
			return [32]byte{}, ErrUnauthorized
		}
	default:
		return [32]byte{}, ErrUnauthorized
	}
	if _, err := VerifySessionCommand(ctx, v.registry, v.root, v.cluster, tokens[0], sc, v.now()); err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256([]byte(g.ActorID)), nil
}
