package tma

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func signHMACInitData(t *testing.T, token string, fields map[string]string) string {
	t.Helper()
	pairs := make([]string, 0, len(fields))
	for k, v := range fields {
		pairs = append(pairs, k+"="+v)
	}
	sort.Strings(pairs)
	secret := hmacSHA256([]byte("WebAppData"), []byte(token))
	sum := hmacSHA256(secret, []byte(strings.Join(pairs, "\n")))
	values := url.Values{}
	for k, v := range fields {
		values.Set(k, v)
	}
	values.Set("hash", hex.EncodeToString(sum))
	return values.Encode()
}

func TestFallbackHMACAndConfirmation(t *testing.T) {
	ctx := context.Background()
	token := "synthetic-bot-token"
	now := time.Unix(1_700_000_000, 0)
	raw := signHMACInitData(t, token, map[string]string{
		"auth_date": strconv.FormatInt(now.Unix(), 10),
		"query_id":  "q-1",
		"user":      `{"id":42,"username":"alice"}`,
	})
	id, err := VerifyInitDataHMAC(token, raw, 5*time.Minute, func() time.Time { return now.Add(time.Minute) })
	if err != nil || id.UserID != 42 || id.QueryID != "q-1" {
		t.Fatalf("hmac verify: %+v %v", id, err)
	}
	if _, err := VerifyInitDataHMAC("wrong-token", raw, 5*time.Minute, func() time.Time { return now }); err == nil {
		t.Fatal("wrong token accepted")
	}
	if _, err := VerifyInitDataHMAC(token, raw+"&query_id=changed", 5*time.Minute, func() time.Time { return now }); err == nil {
		t.Fatal("tampered initData accepted")
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	handler, err := FallbackHandler(token, priv, 5*time.Minute, 2*time.Minute, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := &FallbackClient{URL: srv.URL, PublicKey: pub, MaxAge: 5 * time.Minute, Now: func() time.Time { return now.Add(time.Minute) }}
	got, err := client.Verify(ctx, raw)
	if err != nil || got.UserID != 42 || got.Username != "alice" {
		t.Fatalf("fallback client: %+v %v", got, err)
	}
	// Expired confirmation is rejected.
	late := &FallbackClient{URL: srv.URL, PublicKey: pub, MaxAge: 5 * time.Minute, Now: func() time.Time { return now.Add(10 * time.Minute) }}
	if _, err := late.Verify(ctx, raw); err == nil {
		t.Fatal("expired confirmation accepted")
	}
	// A different key is rejected.
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	wrong := &FallbackClient{URL: srv.URL, PublicKey: otherPub, MaxAge: 5 * time.Minute, Now: func() time.Time { return now.Add(time.Minute) }}
	if _, err := wrong.Verify(ctx, raw); err == nil {
		t.Fatal("wrong signing key accepted")
	}
}

func TestLoginWidgetHMACAndFallbackConfirmation(t *testing.T) {
	ctx := context.Background()
	token := "synthetic-bot-token"
	now := time.Unix(1_700_000_000, 0)
	fields := map[string]string{
		"id":         "42",
		"first_name": "Alice",
		"username":   "alice",
		"auth_date":  strconv.FormatInt(now.Unix(), 10),
	}
	secret := sha256.Sum256([]byte(token))
	pairs := make([]string, 0, len(fields))
	for k, v := range fields {
		pairs = append(pairs, k+"="+v)
	}
	sort.Strings(pairs)
	signed := map[string]string{}
	for k, v := range fields {
		signed[k] = v
	}
	signed["hash"] = hex.EncodeToString(hmacSHA256(secret[:], []byte(strings.Join(pairs, "\n"))))
	id, err := VerifyLoginWidgetHMAC(token, signed, 5*time.Minute, func() time.Time { return now.Add(time.Minute) })
	if err != nil || id.UserID != 42 || id.Username != "alice" {
		t.Fatalf("login widget verify: %+v %v", id, err)
	}
	if _, err := VerifyLoginWidgetHMAC("wrong-token", signed, 5*time.Minute, func() time.Time { return now }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wrong token: %v", err)
	}
	tampered := map[string]string{}
	for k, v := range signed {
		tampered[k] = v
	}
	tampered["first_name"] = "Mallory"
	if _, err := VerifyLoginWidgetHMAC(token, tampered, 5*time.Minute, func() time.Time { return now }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("tampered data: %v", err)
	}
	if _, err := VerifyLoginWidgetHMAC(token, signed, 5*time.Minute, func() time.Time { return now.Add(10 * time.Minute) }); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired data: %v", err)
	}
	if _, err := VerifyLoginWidgetHMAC(token, signed, 5*time.Minute, func() time.Time { return now.Add(-2 * time.Minute) }); !errors.Is(err, ErrExpired) {
		t.Fatalf("future data: %v", err)
	}

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	handler, err := FallbackHandler(token, priv, 5*time.Minute, 2*time.Minute, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := &FallbackClient{URL: srv.URL, PublicKey: pub, MaxAge: 5 * time.Minute, Now: func() time.Time { return now.Add(time.Minute) }}
	got, err := client.VerifyTelegramLogin(ctx, signed)
	if err != nil || got.UserID != 42 || got.Username != "alice" {
		t.Fatalf("fallback web login: %+v %v", got, err)
	}
	late := &FallbackClient{URL: srv.URL, PublicKey: pub, MaxAge: 5 * time.Minute, Now: func() time.Time { return now.Add(10 * time.Minute) }}
	if _, err := late.VerifyTelegramLogin(ctx, signed); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired web confirmation: %v", err)
	}
	expiredSigned := map[string]string{}
	for k, v := range signed {
		expiredSigned[k] = v
	}
	expiredSigned["auth_date"] = strconv.FormatInt(now.Add(-10*time.Minute).Unix(), 10)
	expiredPairs := []string{"auth_date=" + expiredSigned["auth_date"], "first_name=Alice", "id=42", "username=alice"}
	sort.Strings(expiredPairs)
	expiredSigned["hash"] = hex.EncodeToString(hmacSHA256(secret[:], []byte(strings.Join(expiredPairs, "\n"))))
	if _, err := VerifyLoginWidgetHMAC(token, expiredSigned, 5*time.Minute, func() time.Time { return now }); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired widget: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/internal/telegram/web/verify", strings.NewReader(`{"data":{"id":"42","hash":"bad"}}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("bad widget via handler: %d", w.Code)
	}
}

func TestFallbackHandlerRejectsBadRequests(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_ = pub
	now := time.Unix(1_700_000_000, 0)
	handler, err := FallbackHandler("token", priv, 5*time.Minute, time.Minute, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path, ctype, body string
		want                      int
	}{
		{http.MethodGet, "/healthz", "", "", http.StatusNoContent},
		{http.MethodPost, "/internal/tma/verify", "text/plain", `{}`, http.StatusUnsupportedMediaType},
		{http.MethodPost, "/internal/tma/verify", "application/json", `{"init_data":"bad"}`, http.StatusForbidden},
		{http.MethodPost, "/internal/tma/verify", "application/json", `{"init_data":"bad","extra":1}`, http.StatusBadRequest},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.ctype != "" {
			req.Header.Set("Content-Type", tc.ctype)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s %s: got %d want %d body=%s", tc.method, tc.path, w.Code, tc.want, w.Body.String())
		}
	}
}
