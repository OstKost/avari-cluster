package mcp_test

import (
	"context"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	mcptransport "github.com/OstKost/avari-cluster/backend/internal/node/transport/mcp"
)

type legacyRoleTokenStore struct{}

func (legacyRoleTokenStore) AuthenticateMCPToken(context.Context, string, time.Time) (accounts.Account, accounts.MCPToken, error) {
	return accounts.Account{ActorID: "admin-1", Role: "web-admin", TelegramUserID: 77}, accounts.MCPToken{ID: "tok-1"}, nil
}

func TestTokenAuthenticatorNormalizesLegacyRole(t *testing.T) {
	p, err := (mcptransport.TokenAuthenticator{Store: legacyRoleTokenStore{}}).Authenticate(context.Background(), "raw")
	if err != nil {
		t.Fatal(err)
	}
	if p.Role != "admin" || p.ActorID != "admin-1" || !p.TelegramBound {
		t.Fatalf("principal = %+v", p)
	}
}
