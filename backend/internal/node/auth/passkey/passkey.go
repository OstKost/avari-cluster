// Package passkey implements the optional WebAuthn passkey login/step-up
// verification for Web Admin. Only public keys and metadata are stored.
package passkey

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
)

var (
	ErrInvalid  = errors.New("invalid passkey input")
	ErrExpired  = errors.New("passkey challenge expired")
	ErrNotFound = errors.New("passkey credential not found")
	ErrReplay   = errors.New("passkey counter rollback")
)

const (
	AlgES256 = -7
	AlgEdDSA = -8
)

type Challenge struct {
	ID        string
	Challenge string
	Login     string
	ActorID   string
	Kind      string
	Expires   time.Time
}

type Manager struct {
	store   *accounts.Store
	rpID    string
	origins map[string]struct{}
	now     func() time.Time
	mu      sync.Mutex
	pending map[string]Challenge
}

func New(store *accounts.Store, rpID string, origins []string, now func() time.Time) (*Manager, error) {
	if store == nil || rpID == "" || len(origins) == 0 {
		return nil, ErrInvalid
	}
	if now == nil {
		now = time.Now
	}
	m := &Manager{store: store, rpID: rpID, origins: map[string]struct{}{}, now: now, pending: map[string]Challenge{}}
	for _, o := range origins {
		o = strings.TrimSpace(o)
		if o == "" || !strings.HasPrefix(o, "https://") && !strings.HasPrefix(o, "http://localhost") {
			return nil, ErrInvalid
		}
		m.origins[o] = struct{}{}
	}
	return m, nil
}

// IssueChallenge creates a one-time challenge for login or registration.
func (m *Manager) RPID() string { return m.rpID }

func (m *Manager) IssueChallenge(kind, login, actorID string) (Challenge, error) {
	if kind != "login" && kind != "register" {
		return Challenge{}, ErrInvalid
	}
	if kind == "login" && login == "" || kind == "register" && actorID == "" {
		return Challenge{}, ErrInvalid
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return Challenge{}, err
	}
	ch := Challenge{ID: base64.RawURLEncoding.EncodeToString(raw[:16]), Challenge: base64.RawURLEncoding.EncodeToString(raw[:]), Login: login, ActorID: actorID, Kind: kind, Expires: m.now().Add(5 * time.Minute)}
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, c := range m.pending {
		if !m.now().Before(c.Expires) {
			delete(m.pending, id)
		}
	}
	if len(m.pending) >= 1024 {
		return Challenge{}, errors.New("passkey challenge capacity reached")
	}
	m.pending[ch.ID] = ch
	return ch, nil
}

func (m *Manager) consume(id string) (Challenge, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.pending[id]
	if ok {
		delete(m.pending, id)
	}
	if !ok || !m.now().Before(c.Expires) {
		return Challenge{}, ErrExpired
	}
	return c, nil
}

type clientData struct {
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	Origin    string `json:"origin"`
}

func (m *Manager) checkClientData(raw []byte, typ string, challenge Challenge) error {
	if len(raw) == 0 || len(raw) > 8192 {
		return ErrInvalid
	}
	var cd clientData
	if json.Unmarshal(raw, &cd) != nil || cd.Type != typ || cd.Challenge != challenge.Challenge {
		return ErrInvalid
	}
	if _, ok := m.origins[cd.Origin]; !ok {
		return ErrInvalid
	}
	return nil
}

func (m *Manager) checkAuthData(ctx context.Context, authData []byte, challenge Challenge, requireUV bool) (uint32, []byte, error) {
	if len(authData) < 37 {
		return 0, nil, ErrInvalid
	}
	h := sha256.Sum256([]byte(m.rpID))
	if !bytes.Equal(authData[:32], h[:]) {
		return 0, nil, ErrInvalid
	}
	flags := authData[32]
	if flags&0x01 == 0 || requireUV && flags&0x04 == 0 {
		return 0, nil, ErrInvalid
	}
	count := binary.BigEndian.Uint32(authData[33:37])
	if len(authData) > 37 {
		if flags&0x40 == 0 {
			return 0, nil, ErrInvalid
		}
		rest := authData[37:]
		if len(rest) < 18 {
			return 0, nil, ErrInvalid
		}
		credLen := int(binary.BigEndian.Uint16(rest[16:18]))
		if credLen < 16 || credLen > 1024 || len(rest) < 18+credLen {
			return 0, nil, ErrInvalid
		}
		credID := rest[18 : 18+credLen]
		coseRaw := rest[18+credLen:]
		pub, alg, err := parseCOSEPublicKey(coseRaw)
		if err != nil {
			return 0, nil, err
		}
		cred := accounts.Passkey{CredentialID: append([]byte(nil), credID...), ActorID: challenge.ActorID, PublicKey: pub, Alg: alg, SignCount: count, RPID: m.rpID, Backup: flags&0x10 != 0}
		if err := m.store.PutPasskey(ctx, cred); err != nil {
			return 0, nil, err
		}
		return count, credID, nil
	}
	return count, nil, nil
}

// CompleteRegistration verifies a WebAuthn registration response and stores
// the public credential. clientDataJSON and attestationObject are raw bytes.
func (m *Manager) CompleteRegistration(ctx context.Context, id string, clientDataJSON, attestationObject []byte) (accounts.Passkey, error) {
	challenge, err := m.consume(id)
	if err != nil || challenge.Kind != "register" || challenge.ActorID == "" {
		return accounts.Passkey{}, ErrExpired
	}
	if err := m.checkClientData(clientDataJSON, "webauthn.create", challenge); err != nil {
		return accounts.Passkey{}, err
	}
	obj, err := decodeCBOR(attestationObject)
	if err != nil {
		return accounts.Passkey{}, ErrInvalid
	}
	att, ok := obj.(map[string]any)
	if !ok {
		return accounts.Passkey{}, ErrInvalid
	}
	authData, ok := att["authData"].([]byte)
	if !ok {
		return accounts.Passkey{}, ErrInvalid
	}
	count, credID, err := m.checkAuthData(ctx, authData, challenge, true)
	if err != nil || len(credID) == 0 {
		return accounts.Passkey{}, ErrInvalid
	}
	cred, err := m.store.GetPasskey(ctx, credID)
	if err != nil {
		return accounts.Passkey{}, err
	}
	cred.SignCount = count
	if err := m.store.UpdatePasskeyCounter(ctx, credID, count); err != nil {
		return accounts.Passkey{}, err
	}
	return cred, nil
}

// AssertionInput is the raw WebAuthn get() response.
type AssertionInput struct {
	CredentialID      []byte
	ClientDataJSON    []byte
	AuthenticatorData []byte
	Signature         []byte
	UserHandle        []byte
}

// CompleteLogin verifies a WebAuthn assertion and returns the bound account.
func (m *Manager) CompleteLogin(ctx context.Context, id string, in AssertionInput) (accounts.Account, error) {
	challenge, err := m.consume(id)
	if err != nil || challenge.Kind != "login" || challenge.Login == "" {
		return accounts.Account{}, ErrExpired
	}
	if err := m.checkClientData(in.ClientDataJSON, "webauthn.get", challenge); err != nil {
		return accounts.Account{}, err
	}
	if len(in.AuthenticatorData) < 37 || len(in.Signature) == 0 || len(in.Signature) > 1024 || len(in.CredentialID) < 16 {
		return accounts.Account{}, ErrInvalid
	}
	cred, err := m.store.GetPasskey(ctx, in.CredentialID)
	if errors.Is(err, accounts.ErrNotFound) {
		return accounts.Account{}, ErrNotFound
	}
	if err != nil {
		return accounts.Account{}, err
	}
	acc, err := m.store.FindByLogin(ctx, challenge.Login)
	if err != nil || acc.ActorID != cred.ActorID {
		return accounts.Account{}, ErrInvalid
	}
	count, _, err := m.verifyAuthData(in.AuthenticatorData, challenge)
	if err != nil {
		return accounts.Account{}, err
	}
	cdHash := sha256.Sum256(in.ClientDataJSON)
	signed := append(append([]byte(nil), in.AuthenticatorData...), cdHash[:]...)
	if !verifySignature(cred, signed, in.Signature) {
		return accounts.Account{}, ErrInvalid
	}
	if count != 0 || cred.SignCount != 0 {
		if count <= cred.SignCount {
			return accounts.Account{}, ErrReplay
		}
		if err := m.store.UpdatePasskeyCounter(ctx, in.CredentialID, count); err != nil {
			return accounts.Account{}, err
		}
	}
	return acc, nil
}

func (m *Manager) verifyAuthData(authData []byte, challenge Challenge) (uint32, []byte, error) {
	if len(authData) < 37 {
		return 0, nil, ErrInvalid
	}
	h := sha256.Sum256([]byte(m.rpID))
	if !bytes.Equal(authData[:32], h[:]) {
		return 0, nil, ErrInvalid
	}
	flags := authData[32]
	if flags&0x01 == 0 || flags&0x04 == 0 {
		return 0, nil, ErrInvalid
	}
	return binary.BigEndian.Uint32(authData[33:37]), nil, nil
}

func verifySignature(cred accounts.Passkey, signed, sig []byte) bool {
	switch cred.Alg {
	case AlgES256:
		x, y := elliptic.Unmarshal(elliptic.P256(), append([]byte{0x04}, cred.PublicKey...))
		if x == nil || y == nil {
			return false
		}
		pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}
		digest := sha256.Sum256(signed)
		return ecdsa.VerifyASN1(pub, digest[:], sig)
	case AlgEdDSA:
		if len(cred.PublicKey) != ed25519.PublicKeySize {
			return false
		}
		return ed25519.Verify(ed25519.PublicKey(cred.PublicKey), signed, sig)
	default:
		return false
	}
}

// parseCOSEPublicKey parses a minimal COSE key map for ES256 or EdDSA and
// returns a canonical public key (P-256 x||y or raw Ed25519 key) and alg.
func parseCOSEPublicKey(raw []byte) ([]byte, int, error) {
	v, err := decodeCBOR(raw)
	if err != nil {
		return nil, 0, ErrInvalid
	}
	m, ok := v.(map[int]any)
	if !ok {
		return nil, 0, ErrInvalid
	}
	kty, _ := m[1].(int)
	alg, _ := m[3].(int)
	switch {
	case kty == 2 && alg == AlgES256:
		crv, _ := m[-1].(int)
		x, xok := m[-2].([]byte)
		y, yok := m[-3].([]byte)
		if crv != 1 || !xok || !yok || len(x) != 32 || len(y) != 32 {
			return nil, 0, ErrInvalid
		}
		pub := append(append([]byte(nil), x...), y...)
		if px, py := elliptic.Unmarshal(elliptic.P256(), append([]byte{0x04}, pub...)); px == nil || py == nil {
			return nil, 0, ErrInvalid
		}
		return pub, AlgES256, nil
	case kty == 1 && alg == AlgEdDSA:
		crv, _ := m[-1].(int)
		x, xok := m[-2].([]byte)
		if crv != 6 || !xok || len(x) != ed25519.PublicKeySize {
			return nil, 0, ErrInvalid
		}
		return append([]byte(nil), x...), AlgEdDSA, nil
	default:
		return nil, 0, ErrInvalid
	}
}

// Minimal CBOR decoder for WebAuthn attestation/COSE structures.
func decodeCBOR(data []byte) (any, error) {
	v, rest, err := cborValue(data, 0)
	if err != nil || len(rest) != 0 {
		return nil, ErrInvalid
	}
	return v, nil
}

func cborHead(data []byte, depth int) (major byte, val uint64, rest []byte, err error) {
	if depth > 32 || len(data) == 0 {
		return 0, 0, nil, ErrInvalid
	}
	b := data[0]
	major = b >> 5
	ai := b & 0x1f
	rest = data[1:]
	switch {
	case ai < 24:
		return major, uint64(ai), rest, nil
	case ai == 24:
		if len(rest) < 1 {
			return 0, 0, nil, ErrInvalid
		}
		return major, uint64(rest[0]), rest[1:], nil
	case ai == 25:
		if len(rest) < 2 {
			return 0, 0, nil, ErrInvalid
		}
		return major, uint64(binary.BigEndian.Uint16(rest[:2])), rest[2:], nil
	case ai == 26:
		if len(rest) < 4 {
			return 0, 0, nil, ErrInvalid
		}
		return major, uint64(binary.BigEndian.Uint32(rest[:4])), rest[4:], nil
	case ai == 27:
		if len(rest) < 8 {
			return 0, 0, nil, ErrInvalid
		}
		return major, binary.BigEndian.Uint64(rest[:8]), rest[8:], nil
	default:
		return 0, 0, nil, ErrInvalid
	}
}

func cborValue(data []byte, depth int) (any, []byte, error) {
	major, val, rest, err := cborHead(data, depth)
	if err != nil {
		return nil, nil, err
	}
	switch major {
	case 0:
		if val > uint64(^uint(0)>>1) {
			return nil, nil, ErrInvalid
		}
		return int(val), rest, nil
	case 1:
		if val > uint64(^uint(0)>>1) {
			return nil, nil, ErrInvalid
		}
		return -1 - int(val), rest, nil
	case 2:
		if val > 65536 || uint64(len(rest)) < val {
			return nil, nil, ErrInvalid
		}
		return append([]byte(nil), rest[:val]...), rest[val:], nil
	case 3:
		if val > 65536 || uint64(len(rest)) < val {
			return nil, nil, ErrInvalid
		}
		return string(rest[:val]), rest[val:], nil
	case 4:
		if val > 1024 {
			return nil, nil, ErrInvalid
		}
		arr := make([]any, 0, val)
		for i := uint64(0); i < val; i++ {
			var v any
			v, rest, err = cborValue(rest, depth+1)
			if err != nil {
				return nil, nil, err
			}
			arr = append(arr, v)
		}
		return arr, rest, nil
	case 5:
		if val > 1024 {
			return nil, nil, ErrInvalid
		}
		m := map[int]any{}
		sm := map[string]any{}
		for i := uint64(0); i < val; i++ {
			var k, v any
			k, rest, err = cborValue(rest, depth+1)
			if err != nil {
				return nil, nil, err
			}
			v, rest, err = cborValue(rest, depth+1)
			if err != nil {
				return nil, nil, err
			}
			if ki, ok := k.(int); ok {
				m[ki] = v
			} else if ks, ok := k.(string); ok {
				sm[ks] = v
			} else {
				return nil, nil, ErrInvalid
			}
		}
		if len(m) > 0 {
			return m, rest, nil
		}
		return sm, rest, nil
	case 7:
		switch val {
		case 20:
			return false, rest, nil
		case 21:
			return true, rest, nil
		case 22:
			return nil, rest, nil
		default:
			return nil, nil, ErrInvalid
		}
	default:
		return nil, nil, fmt.Errorf("unsupported cbor major %d", major)
	}
}

// helper for tests to build minimal CBOR values
func encodeTestCBOR(v any) []byte {
	var b bytes.Buffer
	var enc func(any)
	enc = func(x any) {
		switch t := x.(type) {
		case int:
			if t >= 0 {
				b.WriteByte(0x00 | 24)
				b.WriteByte(byte(t))
			} else {
				b.WriteByte(0x20 | 24)
				b.WriteByte(byte(-1 - t))
			}
		case []byte:
			b.WriteByte(0x40 | 24)
			b.WriteByte(byte(len(t)))
			b.Write(t)
		case string:
			b.WriteByte(0x60 | 24)
			b.WriteByte(byte(len(t)))
			b.WriteString(t)
		case map[int]any:
			b.WriteByte(0xa0 | byte(len(t)))
			for k, val := range t {
				enc(k)
				enc(val)
			}
		case map[string]any:
			b.WriteByte(0xa0 | byte(len(t)))
			for k, val := range t {
				enc(k)
				enc(val)
			}
		default:
			panic("unsupported test cbor")
		}
	}
	enc(v)
	return b.Bytes()
}

// TestCOSEPublicKey builds a synthetic COSE map for unit tests.
func TestCOSEPublicKey(alg int, x, y []byte) []byte {
	if alg == AlgEdDSA {
		return encodeTestCBOR(map[int]any{1: 1, 3: AlgEdDSA, -1: 6, -2: x})
	}
	return encodeTestCBOR(map[int]any{1: 2, 3: AlgES256, -1: 1, -2: x, -3: y})
}

// TestAttestationObject builds a synthetic attestation object for tests.
func TestAttestationObject(authData []byte) []byte {
	return encodeTestCBOR(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": authData})
}

// VerifyES256Signature is exported for tests.
func VerifyES256Signature(pub *ecdsa.PublicKey, message, sig []byte) bool {
	digest := sha256.Sum256(message)
	return ecdsa.VerifyASN1(pub, digest[:], sig)
}

// SignES256 creates a synthetic DER signature for tests.
func SignES256(key *ecdsa.PrivateKey, message []byte) ([]byte, error) {
	digest := sha256.Sum256(message)
	return ecdsa.SignASN1(rand.Reader, key, digest[:])
}

// BigIntPad returns a 32-byte big-endian coordinate.
func BigIntPad(v *big.Int) []byte {
	out := make([]byte, 32)
	v.FillBytes(out)
	return out
}
