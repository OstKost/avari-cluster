// Package signing is the single compact-JWS EdDSA codec for Node envelopes:
// authority grants/events, session commands, catalog pages/receipts, owner
// results and snapshots. Every envelope uses exactly one protected `typ`
// header and no other unprotected/extra parameters.
package signing

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"

	jose "github.com/go-jose/go-jose/v4"
)

const MaxTokenSize = 65536

var ErrInvalid = errors.New("invalid signed envelope")

// Sign serializes payload as JSON and returns a compact JWS with header
// typ=typ signed by key.
func Sign(key ed25519.PrivateKey, typ string, payload any) (string, error) {
	if len(key) != ed25519.PrivateKeySize || typ == "" || payload == nil {
		return "", ErrInvalid
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(raw)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

// Verify checks the single EdDSA signature, the exact enforced header set and
// the expected typ, then returns the raw JSON payload.
func Verify(compact, typ string, key ed25519.PublicKey) ([]byte, error) {
	if len(compact) == 0 || len(compact) > MaxTokenSize || len(key) != ed25519.PublicKeySize || typ == "" {
		return nil, ErrInvalid
	}
	signed, err := jose.ParseSignedCompact(compact, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(signed.Signatures) != 1 {
		return nil, ErrInvalid
	}
	header := signed.Signatures[0].Protected
	if header.ExtraHeaders[jose.HeaderType] != typ || header.KeyID != "" || header.JSONWebKey != nil || header.Nonce != "" || len(header.ExtraHeaders) != 1 {
		return nil, ErrInvalid
	}
	raw, err := signed.Verify(key)
	if err != nil {
		return nil, ErrInvalid
	}
	return raw, nil
}

// Type returns the protected `typ` header without verifying the signature.
// It is only for routing an envelope to the verifier for that type.
func Type(compact string) string {
	signed, err := jose.ParseSignedCompact(compact, []jose.SignatureAlgorithm{jose.EdDSA})
	if err != nil || len(signed.Signatures) != 1 {
		return ""
	}
	v, _ := signed.Signatures[0].Protected.ExtraHeaders[jose.HeaderType].(string)
	return v
}
