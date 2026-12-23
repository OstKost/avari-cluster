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

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/signing"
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

// Verify checks a role-scoped session command envelope. Grant-bound legacy
// command envelopes are rejected for mutations: the session role is the only
// authority for commands.
func (v *Verifier) Verify(ctx context.Context, cmd profiles.Command, envelope []byte) error {
	_, err := v.VerifyActor(ctx, cmd, envelope)
	return err
}

// VerifyActor returns the SHA-256 fingerprint of the verified initiating
// subject after checking the role policy, payload digest, command/payload
// binding and fresh-trust requirement for critical actions.
func (v *Verifier) VerifyActor(ctx context.Context, cmd profiles.Command, envelope []byte) ([32]byte, error) {
	if err := ctx.Err(); err != nil {
		return [32]byte{}, err
	}
	if cmd.Validate() != nil {
		return [32]byte{}, ErrUnauthorized
	}
	return v.verifyScoped(ctx, cmd, envelope, true)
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
	_, err := v.verifyScoped(ctx, profiles.Command{OwnerID: owner, ProfileID: profile, OperationID: nonce, ExpectedVersion: version, Kind: "export"}, envelope, true)
	return err
}

func (v *Verifier) verifyScoped(ctx context.Context, cmd profiles.Command, envelope []byte, allowLegacyExport bool) ([32]byte, error) {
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
	if !allowLegacyExport {
		return [32]byte{}, ErrUnauthorized
	}
	return v.verifyLegacyExport(ctx, cmd, tokens)
}

// verifyLegacyExport accepts the historical grant v2 + command proof used only
// for direct Owner export over mTLS. It never admits a durable mutation.
func (v *Verifier) verifyLegacyExport(ctx context.Context, cmd profiles.Command, tokens []string) ([32]byte, error) {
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
	raw, err := signing.Verify(compact, typ, key)
	if err != nil {
		return nil, ErrUnauthorized
	}
	return raw, nil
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
	dec := json.NewDecoder(strings.NewReader(tokens[1]))
	dec.DisallowUnknownFields()
	var sc SessionCommand
	if dec.Decode(&sc) != nil || dec.Decode(new(any)) == nil || !validSessionCommand(sc) {
		return [32]byte{}, ErrUnauthorized
	}
	role, roleScoped := strings.CutPrefix(tokens[0], "role:")
	if roleScoped {
		if !validSessionRole(role) || sc.Role != role || !RoleAllows(role, sc.Action) {
			return [32]byte{}, ErrUnauthorized
		}
		if IsCriticalGrantAction(sc.Action) {
			guard, ok := v.registry.(interface {
				RequireFresh(context.Context) error
			})
			if !ok {
				return [32]byte{}, ErrUnauthorized
			}
			if err := guard.RequireFresh(ctx); err != nil {
				return [32]byte{}, err
			}
		}
	} else {
		g, err := ParseGrantV3(tokens[0], v.root, v.cluster)
		if err != nil {
			return [32]byte{}, ErrUnauthorized
		}
		if g.ActorID != sc.ActorID {
			return [32]byte{}, ErrUnauthorized
		}
	}
	sum := sha256.Sum256([]byte(tokens[2]))
	if hex.EncodeToString(sum[:]) != sc.PayloadSHA256 {
		return [32]byte{}, ErrUnauthorized
	}
	base := profiles.Command{
		OperationID:     sc.OperationID,
		ProfileID:       sc.ProfileID,
		OwnerID:         sc.OwnerID,
		ExpectedVersion: sc.ExpectedVersion,
	}
	built, err := commands.BuildProfileCommand(sc.Action, []byte(tokens[2]), base, sc.ActorID)
	if err != nil || built != cmd {
		return [32]byte{}, ErrUnauthorized
	}
	if !roleScoped {
		if _, err := VerifySessionCommand(ctx, v.registry, v.root, v.cluster, tokens[0], sc, v.now()); err != nil {
			return [32]byte{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256([]byte(sc.ActorID)), nil
}
