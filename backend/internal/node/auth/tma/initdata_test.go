package tma

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func signInitData(t *testing.T, key ed25519.PrivateKey, botID int64, fields map[string]string, padded bool) string {
	t.Helper()
	values := url.Values{}
	for key, value := range fields {
		values.Set(key, value)
	}
	pairs := make([]string, 0, len(fields))
	for key, value := range fields {
		pairs = append(pairs, key+"="+value)
	}
	sort.Strings(pairs)
	check := strconv.FormatInt(botID, 10) + ":WebAppData\n" + strings.Join(pairs, "\n")
	signature := ed25519.Sign(key, []byte(check))
	if padded {
		values.Set("signature", base64.URLEncoding.EncodeToString(signature))
	} else {
		values.Set("signature", base64.RawURLEncoding.EncodeToString(signature))
	}
	values.Set("hash", "unauthenticated-without-bot-token")
	return values.Encode()
}

func TestVerifySyntheticInitData(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	raw := signInitData(t, priv, 123456, map[string]string{
		"auth_date":     strconv.FormatInt(now.Unix(), 10),
		"query_id":      "AAEAAQ",
		"user":          `{"id":42,"username":"alice"}`,
		"chat_type":     "private",
		"chat_instance": "1",
	}, false)
	identity, err := Verifier{BotID: 123456, PublicKey: pub, MaxAge: 5 * time.Minute, Now: func() time.Time { return now.Add(time.Minute) }}.Verify(raw)
	if err != nil {
		t.Fatal(err)
	}
	if identity.UserID != 42 || identity.Username != "alice" || identity.QueryID != "AAEAAQ" || !identity.AuthDate.Equal(now) {
		t.Fatalf("unexpected identity: %+v", identity)
	}
	if _, ok := identity.Fields["signature"]; ok {
		t.Fatal("signature leaked into identity fields")
	}
	if _, ok := identity.Fields["hash"]; ok {
		t.Fatal("hash leaked into identity fields")
	}
}

func TestVerifyPaddedSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	raw := signInitData(t, priv, 7, map[string]string{
		"auth_date": strconv.FormatInt(now.Unix(), 10),
		"user":      `{"id":7,"username":"bob"}`,
	}, true)
	if _, err := (Verifier{BotID: 7, PublicKey: pub, MaxAge: time.Hour, Now: func() time.Time { return now }}).Verify(raw); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyOfficialTelegramExample(t *testing.T) {
	key, err := ParsePublicKey(ProductionPublicKeyHex)
	if err != nil {
		t.Fatal(err)
	}
	raw := "user=%7B%22id%22%3A279058397%2C%22first_name%22%3A%22Vladislav%20%2B%20-%20%3F%20%5C%2F%22%2C%22last_name%22%3A%22Kibenko%22%2C%22username%22%3A%22vdkfrost%22%2C%22language_code%22%3A%22ru%22%2C%22is_premium%22%3Atrue%2C%22allows_write_to_pm%22%3Atrue%2C%22photo_url%22%3A%22https%3A%5C%2F%5C%2Ft.me%5C%2Fi%5C%2Fuserpic%5C%2F320%5C%2F4FPEE4tmP3ATHa57u6MqTDih13LTOiMoKoLDRG4PnSA.svg%22%7D&chat_instance=8134722200314281151&chat_type=private&auth_date=1733584787&hash=2174df5b000556d044f3f020384e879c8efcab55ddea2ced4eb752e93e7080d6&signature=zL-ucjNyREiHDE8aihFwpfR9aggP2xiAo3NSpfe-p7IbCisNlDKlo7Kb6G4D0Ao2mBrSgEk4maLSdv6MLIlADQ"
	identity, err := Verifier{
		BotID:     7342037359,
		PublicKey: key,
		MaxAge:    5 * time.Minute,
		Now:       func() time.Time { return time.Unix(1733584787+60, 0) },
	}.Verify(raw)
	if err != nil {
		t.Fatal(err)
	}
	if identity.UserID != 279058397 || identity.Username != "vdkfrost" || identity.ChatInstance != "8134722200314281151" {
		t.Fatalf("unexpected identity: %+v", identity)
	}
}

func TestVerifyRejections(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	base := func() map[string]string {
		return map[string]string{
			"auth_date": strconv.FormatInt(now.Unix(), 10),
			"user":      `{"id":42,"username":"alice"}`,
		}
	}
	verifier := Verifier{BotID: 123, PublicKey: pub, MaxAge: 5 * time.Minute, Now: func() time.Time { return now }}
	t.Run("missing signature", func(t *testing.T) {
		raw := "auth_date=" + strconv.FormatInt(now.Unix(), 10) + "&user=%7B%22id%22%3A42%7D"
		if _, err := verifier.Verify(raw); !errors.Is(err, ErrMissingSignature) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("wrong bot id", func(t *testing.T) {
		raw := signInitData(t, priv, 123, base(), false)
		v := verifier
		v.BotID = 124
		if _, err := v.Verify(raw); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("tampered field", func(t *testing.T) {
		raw := signInitData(t, priv, 123, base(), false) + "&query_id=changed"
		if _, err := verifier.Verify(raw); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("expired", func(t *testing.T) {
		raw := signInitData(t, priv, 123, base(), false)
		v := verifier
		v.Now = func() time.Time { return now.Add(6 * time.Minute) }
		if _, err := v.Verify(raw); !errors.Is(err, ErrExpired) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("future", func(t *testing.T) {
		raw := signInitData(t, priv, 123, base(), false)
		v := verifier
		v.Now = func() time.Time { return now.Add(-2 * time.Minute) }
		if _, err := v.Verify(raw); !errors.Is(err, ErrExpired) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("invalid user", func(t *testing.T) {
		fields := base()
		fields["user"] = `{"username":"no-id"}`
		raw := signInitData(t, priv, 123, fields, false)
		if _, err := verifier.Verify(raw); !errors.Is(err, ErrInvalidUser) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("duplicate key", func(t *testing.T) {
		raw := signInitData(t, priv, 123, base(), false) + "&auth_date=" + strconv.FormatInt(now.Unix(), 10)
		if _, err := verifier.Verify(raw); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("invalid signature encoding", func(t *testing.T) {
		raw := "auth_date=" + strconv.FormatInt(now.Unix(), 10) + "&user=%7B%22id%22%3A42%7D&signature=not-base64!"
		if _, err := verifier.Verify(raw); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("invalid config", func(t *testing.T) {
		if _, err := (Verifier{}).Verify("x"); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestParsePublicKey(t *testing.T) {
	for _, value := range []string{ProductionPublicKeyHex, TestPublicKeyHex} {
		key, err := ParsePublicKey(value)
		if err != nil || len(key) != ed25519.PublicKeySize {
			t.Fatalf("parse %s: %v", value, err)
		}
		if hex.EncodeToString(key) != value {
			t.Fatal("key round-trip mismatch")
		}
	}
	for _, value := range []string{"", "zz", strings.Repeat("00", ed25519.PublicKeySize-1)} {
		if _, err := ParsePublicKey(value); !errors.Is(err, ErrInvalid) {
			t.Fatalf("parse %q: %v", value, err)
		}
	}
}
