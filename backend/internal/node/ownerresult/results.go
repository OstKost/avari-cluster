// Package ownerresult signs and verifies experimental Owner results.
package ownerresult

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	jose "github.com/go-jose/go-jose/v4"
)

var ErrInvalidResult = errors.New("invalid signed owner result")
var ErrNotReady = errors.New("owner result not ready")

type Source interface {
	OwnerResult(context.Context, string, string) (profiles.OwnerResult, error)
}
type OwnerKeys interface {
	ResolveOwner(context.Context, string) (ed25519.PublicKey, error)
}
type Sink interface {
	ImportDecision(context.Context, string, string, profiles.Decision) error
	ImportRuntimeConfirmation(context.Context, string, string, profiles.Profile) error
}

type Publisher struct {
	cluster, owner string
	signer, pages  jose.Signer
	source         Source
}

func NewPublisher(cluster, owner string, private ed25519.PrivateKey, source Source) (*Publisher, error) {
	if cluster == "" || owner == "" || len(private) != ed25519.PrivateKeySize || source == nil {
		return nil, ErrInvalidResult
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: append(ed25519.PrivateKey(nil), private...)}, (&jose.SignerOptions{}).WithType("avari-owner-result-v1"))
	if err != nil {
		return nil, err
	}
	pages, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: append(ed25519.PrivateKey(nil), private...)}, (&jose.SignerOptions{}).WithType(snapshotType))
	if err != nil {
		return nil, err
	}
	return &Publisher{pages: pages, cluster: cluster, owner: owner, signer: signer, source: source}, nil
}

// Get signs only decisions read from local Owner storage. Applied represents a
// previously confirmed runtime observation, not current runtime health.
func (p *Publisher) Get(ctx context.Context, operationID string) (string, error) {
	if operationID == "" {
		return "", ErrInvalidResult
	}
	result, err := p.source.OwnerResult(ctx, p.owner, operationID)
	if err != nil {
		return "", err
	}
	state := "Conflict"
	profileID, protocol := "", ""
	var version uint64
	revoked := false
	if result.Decision.Status == profiles.DecisionAccepted && result.Decision.Profile != nil {
		profile := result.Decision.Profile
		if profile.OwnerID != p.owner || profile.ID == "" || profile.Protocol == "" || profile.Version == 0 || !profile.ValidRotation() {
			return "", ErrInvalidResult
		}
		profileID, protocol, version, revoked = profile.ID, profile.Protocol, profile.Version, profile.Revoked
		state = "Applying"
		if result.Applied {
			state = "Applied"
		}
	} else if result.Decision.Status == profiles.DecisionRejected {
		if result.Decision.Profile != nil || result.Applied || !validDigest(result.Decision.RejectionDigest) {
			return "", ErrInvalidResult
		}
		state = "Rejected"
	} else if result.Decision.Status != profiles.DecisionConflict || result.Decision.Profile != nil || result.Applied {
		return "", ErrInvalidResult
	}
	fields := []any{"avari-owner-result-v1", p.cluster, p.owner, operationID, state, profileID, protocol, version, revoked}
	if state == "Rejected" {
		fields = append(fields, result.Decision.RejectionDigest)
	} else if result.Decision.RejectionDigest != "" {
		return "", ErrInvalidResult
	}
	if profile := result.Decision.Profile; profile != nil && profile.Blocked {
		fields = append(fields, profile.RotatedAt, true)
	} else if profile := result.Decision.Profile; profile != nil && profile.RotatedAt != 0 {
		fields = append(fields, profile.RotatedAt)
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	signed, err := p.signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

func validDigest(value string) bool {
	b, err := hex.DecodeString(value)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == value
}

type Verifier struct {
	cluster string
	keys    OwnerKeys
}

func NewVerifier(cluster string, keys OwnerKeys) (*Verifier, error) {
	if cluster == "" || keys == nil {
		return nil, ErrInvalidResult
	}
	return &Verifier{cluster: cluster, keys: keys}, nil
}

// Verify resolves the expected Owner's current signing key independently of
// the transport and binds the signature to the cluster and operation ID.
func (v *Verifier) Verify(ctx context.Context, owner, operationID, token string) (profiles.OwnerResult, error) {
	if owner == "" || operationID == "" || len(token) == 0 || len(token) > 65536 {
		return profiles.OwnerResult{}, ErrInvalidResult
	}
	key, err := v.keys.ResolveOwner(ctx, owner)
	if err != nil {
		return profiles.OwnerResult{}, fmt.Errorf("resolve owner: %w", err)
	}
	if len(key) != ed25519.PublicKeySize {
		return profiles.OwnerResult{}, ErrInvalidResult
	}
	signed, err := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(signed.Signatures) != 1 {
		return profiles.OwnerResult{}, ErrInvalidResult
	}
	header := signed.Signatures[0].Protected
	if header.ExtraHeaders[jose.HeaderType] != "avari-owner-result-v1" || header.KeyID != "" || header.JSONWebKey != nil || header.Nonce != "" || len(header.ExtraHeaders) != 1 {
		return profiles.OwnerResult{}, ErrInvalidResult
	}
	payload, err := signed.Verify(key)
	if err != nil {
		return profiles.OwnerResult{}, ErrInvalidResult
	}
	var fields []json.RawMessage
	if json.Unmarshal(payload, &fields) != nil || (len(fields) != 9 && len(fields) != 10 && len(fields) != 11) {
		return profiles.OwnerResult{}, ErrInvalidResult
	}
	var typ, cluster, signer, op, state, profileID, protocol string
	var version uint64
	var revoked bool
	values := []any{&typ, &cluster, &signer, &op, &state, &profileID, &protocol, &version, &revoked}
	for i := range values {
		if string(fields[i]) == "null" || json.Unmarshal(fields[i], values[i]) != nil {
			return profiles.OwnerResult{}, ErrInvalidResult
		}
	}
	if typ != "avari-owner-result-v1" || cluster != v.cluster || signer != owner || op != operationID {
		return profiles.OwnerResult{}, ErrInvalidResult
	}
	if state == "Rejected" {
		var digest string
		if len(fields) != 10 || profileID != "" || protocol != "" || version != 0 || revoked || json.Unmarshal(fields[9], &digest) != nil || !validDigest(digest) {
			return profiles.OwnerResult{}, ErrInvalidResult
		}
		return profiles.OwnerResult{Decision: profiles.Decision{Status: profiles.DecisionRejected, RejectionDigest: digest}}, nil
	}
	switch state {
	case "Conflict":
		if len(fields) != 9 || profileID != "" || protocol != "" || version != 0 || revoked {
			return profiles.OwnerResult{}, ErrInvalidResult
		}
		return profiles.OwnerResult{Decision: profiles.Decision{Status: profiles.DecisionConflict}}, nil
	case "Applying", "Applied":
		if profileID == "" || protocol == "" || version == 0 {
			return profiles.OwnerResult{}, ErrInvalidResult
		}
		profile := profiles.Profile{ID: profileID, OwnerID: owner, Protocol: protocol, Version: version, Revoked: revoked}
		if len(fields) == 10 {
			if json.Unmarshal(fields[9], &profile.RotatedAt) != nil || profile.RotatedAt == 0 || !profile.ValidRotation() {
				return profiles.OwnerResult{}, ErrInvalidResult
			}
		}
		if len(fields) == 11 {
			var blocked bool
			if json.Unmarshal(fields[9], &profile.RotatedAt) != nil || json.Unmarshal(fields[10], &blocked) != nil || !blocked || !profile.ValidRotation() {
				return profiles.OwnerResult{}, ErrInvalidResult
			}
			profile.Blocked = blocked
		}
		return profiles.OwnerResult{Decision: profiles.Decision{Status: profiles.DecisionAccepted, Profile: &profile}, Applied: state == "Applied"}, nil
	default:
		return profiles.OwnerResult{}, ErrInvalidResult
	}
}

type Receiver struct {
	verifier *Verifier
	sink     Sink
}

func NewReceiver(cluster string, keys OwnerKeys, sink Sink) (*Receiver, error) {
	if sink == nil {
		return nil, ErrInvalidResult
	}
	verifier, err := NewVerifier(cluster, keys)
	if err != nil {
		return nil, err
	}
	return &Receiver{verifier: verifier, sink: sink}, nil
}

func (r *Receiver) Import(ctx context.Context, owner, operationID, token string) error {
	result, err := r.verifier.Verify(ctx, owner, operationID, token)
	if err != nil {
		return err
	}
	if result.Decision.Status == profiles.DecisionRejected {
		source, ok := r.sink.(interface {
			SignedCommand(context.Context, string) (profiles.Command, []byte, error)
		})
		if !ok {
			return ErrInvalidResult
		}
		cmd, envelope, err := source.SignedCommand(ctx, operationID)
		if err != nil {
			return err
		}
		digest, err := profiles.RejectionDigest(cmd, envelope)
		if err != nil || cmd.OperationID != operationID || cmd.OwnerID != owner || digest != result.Decision.RejectionDigest {
			return ErrInvalidResult
		}
		registry, ok := r.verifier.keys.(interface {
			ConfirmRevoked(context.Context, profiles.Command, []byte) bool
		})
		if !ok || !registry.ConfirmRevoked(ctx, cmd, envelope) {
			return ErrInvalidResult
		}
	}
	if err := r.sink.ImportDecision(ctx, owner, operationID, result.Decision); err != nil {
		return err
	}
	if result.Applied {
		return r.sink.ImportRuntimeConfirmation(ctx, owner, operationID, *result.Decision.Profile)
	}
	return nil
}

type RemoteSource interface {
	GetOwnerResult(context.Context, string, string) (string, error)
}

// Pull retrieves a result and validates its Owner signature before import.
func (r *Receiver) Pull(ctx context.Context, source RemoteSource, owner, operationID string) error {
	if source == nil {
		return ErrInvalidResult
	}
	token, err := source.GetOwnerResult(ctx, owner, operationID)
	if err != nil {
		return fmt.Errorf("retrieve owner result: %w", err)
	}
	return r.Import(ctx, owner, operationID, token)
}
