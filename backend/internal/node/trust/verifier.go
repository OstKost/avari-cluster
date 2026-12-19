// Package trust contains an experimental signed-command verifier.
// The wire format remains a proposal until the Security ADR is accepted.
package trust

import (
	"context"
	"crypto/ed25519"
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
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(envelope) == 0 || len(envelope) > 65536 || cmd.Validate() != nil {
		return ErrUnauthorized
	}
	var tokens []string
	if json.Unmarshal(envelope, &tokens) != nil || len(tokens) != 2 || tokens[0] == "" || tokens[1] == "" {
		return ErrUnauthorized
	}
	grantBytes, err := verifyJWS(tokens[0], "avari-grant-v1", v.root)
	if err != nil {
		return ErrUnauthorized
	}
	grant, ok := array(grantBytes, 9)
	if !ok {
		return ErrUnauthorized
	}
	var typ, cluster, grantID, owner, profile, kind string
	var subject []byte
	var notBefore, expires int64
	if !decode(grant[0], &typ) || !decode(grant[1], &cluster) || !decode(grant[2], &grantID) || !decode(grant[3], &subject) || !decode(grant[4], &owner) || !decode(grant[5], &profile) || !decode(grant[6], &kind) || !decode(grant[7], &notBefore) || !decode(grant[8], &expires) {
		return ErrUnauthorized
	}
	now := v.now().Unix()
	if typ != "avari-grant-v1" || cluster != v.cluster || grantID == "" || len(subject) != ed25519.PublicKeySize || owner != cmd.OwnerID || profile != cmd.ProfileID || kind != string(cmd.Kind) || notBefore <= 0 || expires <= notBefore || now < notBefore || now >= expires {
		return ErrUnauthorized
	}
	commandBytes, err := verifyJWS(tokens[1], "avari-command-v1", ed25519.PublicKey(subject))
	if err != nil {
		return ErrUnauthorized
	}
	fields, ok := array(commandBytes, 9)
	if !ok {
		return ErrUnauthorized
	}
	var commandType, commandCluster, commandGrant string
	var signed profiles.Command
	if !decode(fields[0], &commandType) || !decode(fields[1], &commandCluster) || !decode(fields[2], &commandGrant) || !decode(fields[3], &signed.OperationID) || !decode(fields[4], &signed.ProfileID) || !decode(fields[5], &signed.OwnerID) || !decode(fields[6], &signed.Protocol) || !decode(fields[7], &signed.ExpectedVersion) || !decode(fields[8], &signed.Kind) {
		return ErrUnauthorized
	}
	if commandType != "avari-command-v1" || commandCluster != v.cluster || commandGrant != grantID || signed != cmd {
		return ErrUnauthorized
	}
	active, err := v.registry.GrantActive(ctx, cluster, grantID, tokens[0])
	if err != nil {
		return err
	}
	if !active {
		return ErrUnauthorized
	}
	return nil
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
