package tma

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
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
