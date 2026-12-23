package mcp

import (
	"context"
	"errors"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/actions"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
)

var ErrUnauthenticated = errors.New("mcp authentication failed")

// Principal is the authenticated actor bound to a valid MCP bearer token.
type Principal struct {
	ActorID       string
	Role          string
	TokenID       string
	Scopes        []string
	TelegramBound bool
}

// AccountTokenStore is the token authentication subset of accounts.Store.
type AccountTokenStore interface {
	AuthenticateMCPToken(ctx context.Context, raw string, now time.Time) (accounts.Account, accounts.MCPToken, error)
}

// TokenAuthenticator adapts accounts token authentication to the MCP handler.
type TokenAuthenticator struct {
	Store AccountTokenStore
	Now   func() time.Time
}

func (a TokenAuthenticator) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Authenticate hashes the bearer token, re-validates the account, Telegram
// binding, role/scope compatibility, revocation and expiry, and updates
// last_used_at. Every failure maps to the same ErrUnauthenticated.
func (a TokenAuthenticator) Authenticate(ctx context.Context, raw string) (Principal, error) {
	if a.Store == nil || raw == "" {
		return Principal{}, ErrUnauthenticated
	}
	acc, token, err := a.Store.AuthenticateMCPToken(ctx, raw, a.now())
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	scopes := append([]string(nil), token.Scopes...)
	if scopes == nil {
		scopes = []string{}
	}
	return Principal{
		ActorID:       acc.ActorID,
		Role:          actions.NormalizeRole(acc.Role),
		TokenID:       token.ID,
		Scopes:        scopes,
		TelegramBound: acc.TelegramUserID > 0,
	}, nil
}
