// Package trust contains an experimental signed-command verifier.
// The wire format remains a proposal until the Security ADR is accepted.
package trust

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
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

// VerifyActor returns the fingerprint of the verified initiating key only
// after checking both signatures, scope, validity and current registry state.
func (v *Verifier) VerifyActor(ctx context.Context, cmd profiles.Command, envelope []byte) ([32]byte, error) {
	if cmd.Validate() != nil {
		return [32]byte{}, ErrUnauthorized
	}
	return v.verify(ctx, cmd, envelope)
}

// VerifyExport checks a read-only proof. Export is deliberately not a valid
// mutation and cannot be submitted to the durable command log.
func (v *Verifier) VerifyExport(ctx context.Context, owner, profile, nonce string, version uint64, envelope []byte) error {
	if owner == "" || profile == "" || nonce == "" || version == 0 {
		return ErrUnauthorized
	}
	_, err := v.verify(ctx, profiles.Command{OwnerID: owner, ProfileID: profile, OperationID: nonce, ExpectedVersion: version, Kind: "export"}, envelope)
	return err
}
func (v *Verifier) verify(ctx context.Context, cmd profiles.Command, envelope []byte) ([32]byte, error) {
	if err := ctx.Err(); err != nil {
		return [32]byte{}, err
	}
	if len(envelope) == 0 || len(envelope) > 65536 {
		return [32]byte{}, ErrUnauthorized
	}
	var tokens []string
	if json.Unmarshal(envelope, &tokens) != nil || len(tokens) != 2 || tokens[0] == "" || tokens[1] == "" {
		return [32]byte{}, ErrUnauthorized
	}
	grant, err := parseGrant(tokens[0], v.root, false)
	if err != nil {
		return [32]byte{}, ErrUnauthorized
	}
	cluster, grantID, kind := grant.cluster, grant.id, grant.action
	critical := kind == "critical:create" || kind == "critical:rotate" || kind == "critical:export"
	if critical {
		kind = kind[len("critical:"):]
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
	now := v.now().Unix()
	if now < grant.start || now >= grant.end {
		return [32]byte{}, ErrUnauthorized
	}
	if critical {
		guard, ok := v.registry.(interface {
			CheckCritical(context.Context, string, string, string) error
		})
		if !ok || guard.CheckCritical(ctx, cluster, grantID, tokens[0]) != nil {
			return [32]byte{}, ErrUnauthorized
		}
		return sha256.Sum256(grant.subject), nil
	}
	active, err := v.registry.GrantActive(ctx, cluster, grantID, tokens[0])
	if err != nil {
		return [32]byte{}, err
	}
	if !active {
		return [32]byte{}, ErrUnauthorized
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
