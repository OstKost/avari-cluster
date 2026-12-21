// Package tma verifies Telegram Mini App initData without requiring the bot
// token. Telegram signs initData with its Ed25519 key; the verifier checks the
// third-party signature against a pinned Telegram public key and bot ID.
package tma

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ProductionPublicKeyHex = "e7bf03a2fa4602af4580703d88dda5bb59f32ed8b02a56c187fe7d34caed242d"
	TestPublicKeyHex       = "40055058a4ee38156a06562e52eece92a771bcd8346a8c4615cb7376eddf72ec"

	maxInitDataBytes = 16 << 10
	maxFutureSkew    = time.Minute
)

var (
	ErrInvalid          = errors.New("invalid telegram init data")
	ErrMissingSignature = errors.New("telegram init data signature missing")
	ErrInvalidUser      = errors.New("invalid telegram init data user")
	ErrExpired          = errors.New("telegram init data expired")
)

// Identity is the authenticated subset of Telegram initData. QueryID and
// AuthDate are available for replay and freshness binding by the caller.
type Identity struct {
	UserID       int64
	Username     string
	AuthDate     time.Time
	QueryID      string
	ChatInstance string
	ChatType     string
	Fields       map[string]string
}

// Verifier validates raw Telegram.WebApp.initData. MaxAge is required and
// bounds the age of auth_date. Now is injectable for tests; nil uses time.Now.
type Verifier struct {
	BotID     int64
	PublicKey ed25519.PublicKey
	MaxAge    time.Duration
	Now       func() time.Time
}

// ParsePublicKey decodes one of Telegram's hexadecimal public keys.
func ParsePublicKey(value string) (ed25519.PublicKey, error) {
	raw, err := hex.DecodeString(value)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, ErrInvalid
	}
	return ed25519.PublicKey(raw), nil
}

// Verify parses raw initData, verifies Telegram's Ed25519 signature over the
// third-party data-check-string, checks auth_date and extracts the user.
func (v Verifier) Verify(raw string) (Identity, error) {
	if v.BotID <= 0 || len(v.PublicKey) != ed25519.PublicKeySize || v.MaxAge <= 0 || raw == "" || len(raw) > maxInitDataBytes {
		return Identity{}, ErrInvalid
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return Identity{}, ErrInvalid
	}
	fields := make(map[string]string, len(values))
	for key, list := range values {
		if len(list) != 1 {
			return Identity{}, ErrInvalid
		}
		fields[key] = list[0]
	}
	signatureText := fields["signature"]
	if signatureText == "" {
		return Identity{}, ErrMissingSignature
	}
	signature, err := decodeSignature(signatureText)
	if err != nil {
		return Identity{}, ErrInvalid
	}
	pairs := make([]string, 0, len(fields)-2)
	for key, value := range fields {
		if key == "hash" || key == "signature" {
			continue
		}
		pairs = append(pairs, key+"="+value)
	}
	sort.Strings(pairs)
	check := strconv.FormatInt(v.BotID, 10) + ":WebAppData\n" + strings.Join(pairs, "\n")
	if !ed25519.Verify(v.PublicKey, []byte(check), signature) {
		return Identity{}, ErrInvalid
	}
	authRaw, ok := fields["auth_date"]
	if !ok {
		return Identity{}, ErrInvalid
	}
	authUnix, err := strconv.ParseInt(authRaw, 10, 64)
	if err != nil || authUnix <= 0 {
		return Identity{}, ErrInvalid
	}
	now := time.Now()
	if v.Now != nil {
		now = v.Now()
	}
	authDate := time.Unix(authUnix, 0)
	if now.Sub(authDate) > v.MaxAge || authDate.After(now.Add(maxFutureSkew)) {
		return Identity{}, ErrExpired
	}
	userRaw, ok := fields["user"]
	if !ok {
		return Identity{}, ErrInvalidUser
	}
	var user struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
	if json.Unmarshal([]byte(userRaw), &user) != nil || user.ID <= 0 {
		return Identity{}, ErrInvalidUser
	}
	delete(fields, "hash")
	delete(fields, "signature")
	return Identity{
		UserID:       user.ID,
		Username:     user.Username,
		AuthDate:     authDate,
		QueryID:      fields["query_id"],
		ChatInstance: fields["chat_instance"],
		ChatType:     fields["chat_type"],
		Fields:       fields,
	}, nil
}

func decodeSignature(value string) ([]byte, error) {
	if strings.ContainsAny(value, "\r\n") {
		return nil, ErrInvalid
	}
	var raw []byte
	var err error
	if strings.HasSuffix(value, "=") {
		raw, err = base64.URLEncoding.Strict().DecodeString(value)
	} else {
		raw, err = base64.RawURLEncoding.Strict().DecodeString(value)
	}
	if err != nil || len(raw) != ed25519.SignatureSize {
		return nil, ErrInvalid
	}
	return raw, nil
}
