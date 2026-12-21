package tma

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const fallbackDomain = "avari-tma-fallback-v1\x00"

// FallbackConfirmation is the short-lived signed confirmation issued by the
// dedicated auth service. Bot Token never leaves that service.
type FallbackConfirmation struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username,omitempty"`
	AuthDate int64  `json:"auth_date"`
	QueryID  string `json:"query_id,omitempty"`
	Expires  int64  `json:"expires"`
}

// VerifyInitDataHMAC validates Telegram WebApp initData with the Bot Token
// HMAC scheme. It is used only by the dedicated fallback auth service.
func VerifyInitDataHMAC(botToken, raw string, maxAge time.Duration, now func() time.Time) (Identity, error) {
	if botToken == "" || raw == "" || len(raw) > maxInitDataBytes || maxAge <= 0 {
		return Identity{}, ErrInvalid
	}
	if now == nil {
		now = time.Now
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return Identity{}, ErrInvalid
	}
	fields := make(map[string]string, len(values))
	for k, list := range values {
		if len(list) != 1 {
			return Identity{}, ErrInvalid
		}
		fields[k] = list[0]
	}
	hashText := fields["hash"]
	if len(hashText) != sha256.Size*2 {
		return Identity{}, ErrInvalid
	}
	presented, err := hex.DecodeString(hashText)
	if err != nil {
		return Identity{}, ErrInvalid
	}
	pairs := make([]string, 0, len(fields))
	for k, v := range fields {
		if k == "hash" || k == "signature" {
			continue
		}
		pairs = append(pairs, k+"="+v)
	}
	sort.Strings(pairs)
	secret := hmacSHA256([]byte("WebAppData"), []byte(botToken))
	expected := hmacSHA256(secret, []byte(strings.Join(pairs, "\n")))
	if !hmac.Equal(presented, expected) {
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
	authDate := time.Unix(authUnix, 0)
	n := now()
	if n.Sub(authDate) > maxAge || authDate.After(n.Add(maxFutureSkew)) {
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
	return Identity{UserID: user.ID, Username: user.Username, AuthDate: authDate, QueryID: fields["query_id"], ChatInstance: fields["chat_instance"], ChatType: fields["chat_type"], Fields: fields}, nil
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

// SignFallbackConfirmation signs a short-lived confirmation for a Node.
func SignFallbackConfirmation(key ed25519.PrivateKey, identity Identity, now time.Time, ttl time.Duration) (payload, signature string, err error) {
	if len(key) != ed25519.PrivateKeySize || identity.UserID <= 0 || ttl <= 0 || ttl%time.Second != 0 {
		return "", "", ErrInvalid
	}
	conf := FallbackConfirmation{UserID: identity.UserID, Username: identity.Username, AuthDate: identity.AuthDate.Unix(), QueryID: identity.QueryID, Expires: now.Add(ttl).Unix()}
	raw, err := json.Marshal(conf)
	if err != nil {
		return "", "", err
	}
	sig := ed25519.Sign(key, append([]byte(fallbackDomain), raw...))
	return base64.RawURLEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(sig), nil
}

// VerifyFallbackConfirmation verifies a signed confirmation and freshness.
func VerifyFallbackConfirmation(pub ed25519.PublicKey, payload, signature string, maxAge time.Duration, now time.Time) (Identity, error) {
	if len(pub) != ed25519.PublicKeySize || payload == "" || signature == "" || maxAge <= 0 {
		return Identity{}, ErrInvalid
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(payload)
	if err != nil || len(raw) == 0 || len(raw) > 4096 {
		return Identity{}, ErrInvalid
	}
	sig, err := base64.RawURLEncoding.Strict().DecodeString(signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return Identity{}, ErrInvalid
	}
	if !ed25519.Verify(pub, append([]byte(fallbackDomain), raw...), sig) {
		return Identity{}, ErrInvalid
	}
	var conf FallbackConfirmation
	if json.Unmarshal(raw, &conf) != nil || conf.UserID <= 0 || conf.AuthDate <= 0 || conf.Expires <= conf.AuthDate {
		return Identity{}, ErrInvalid
	}
	if now.Unix() >= conf.Expires || now.Unix()-conf.AuthDate > int64(maxAge/time.Second) {
		return Identity{}, ErrExpired
	}
	return Identity{UserID: conf.UserID, Username: conf.Username, AuthDate: time.Unix(conf.AuthDate, 0), QueryID: conf.QueryID}, nil
}

// FallbackHandler serves the dedicated fallback auth service endpoint. It
// holds the Bot Token and never logs initData or the token.
func FallbackHandler(botToken string, key ed25519.PrivateKey, maxAge, ttl time.Duration, now func() time.Time) (http.Handler, error) {
	if botToken == "" || len(key) != ed25519.PrivateKeySize || maxAge <= 0 || ttl <= 0 {
		return nil, ErrInvalid
	}
	if now == nil {
		now = time.Now
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /internal/tma/verify", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		var req struct {
			InitData string `json:"init_data"`
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 32<<10))
		if err != nil || len(body) == 0 || len(body) > 24<<10 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || req.InitData == "" || len(req.InitData) > maxInitDataBytes {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		identity, err := VerifyInitDataHMAC(botToken, req.InitData, maxAge, now)
		if err != nil {
			if errors.Is(err, ErrExpired) {
				w.WriteHeader(http.StatusUnauthorized)
			} else {
				w.WriteHeader(http.StatusForbidden)
			}
			return
		}
		payload, sig, err := SignFallbackConfirmation(key, identity, now(), ttl)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"payload": payload, "signature": sig})
	})
	return mux, nil
}

// FallbackClient calls the dedicated auth service and verifies its signed
// short-lived confirmation. It never receives the Bot Token.
type FallbackClient struct {
	URL       string
	PublicKey ed25519.PublicKey
	MaxAge    time.Duration
	HTTP      *http.Client
	Now       func() time.Time
}

func (c *FallbackClient) Verify(ctx context.Context, raw string) (Identity, error) {
	if c == nil || c.URL == "" || len(c.PublicKey) != ed25519.PublicKeySize || c.MaxAge <= 0 || raw == "" {
		return Identity{}, ErrInvalid
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	body, err := json.Marshal(map[string]string{"init_data": raw})
	if err != nil {
		return Identity{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+"/internal/tma/verify", bytes.NewReader(body))
	if err != nil {
		return Identity{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return Identity{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Identity{}, ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if err != nil || len(data) > 8<<10 {
		return Identity{}, ErrInvalid
	}
	var out struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}
	if json.Unmarshal(data, &out) != nil {
		return Identity{}, ErrInvalid
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	return VerifyFallbackConfirmation(c.PublicKey, out.Payload, out.Signature, c.MaxAge, now())
}
