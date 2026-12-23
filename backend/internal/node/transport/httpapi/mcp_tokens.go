package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
)

const defaultMCPTokenTTL = 90 * 24 * time.Hour

type mcpTokenView struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Scopes     []string `json:"scopes"`
	CreatedAt  string   `json:"created_at"`
	ExpiresAt  string   `json:"expires_at"`
	RevokedAt  string   `json:"revoked_at,omitempty"`
	LastUsedAt string   `json:"last_used_at,omitempty"`
	Active     bool     `json:"active"`
}

func mcpTokenTime(sec int64) string {
	return time.Unix(sec, 0).UTC().Format(time.RFC3339)
}

// listMCPTokens returns safe metadata of the authenticated actor's own MCP
// tokens. Raw tokens and hashes are never returned.
func (a *AuthService) listMCPTokens(w http.ResponseWriter, r *http.Request) {
	s, _, ok := a.AuthorizeSession(w, r, false)
	if !ok {
		return
	}
	acc, err := a.Accounts.FindByActor(r.Context(), s.ActorID)
	if err != nil {
		if errors.Is(err, accounts.ErrNotFound) {
			writeAuthError(w, http.StatusNotFound, "account_not_found", "account not found")
			return
		}
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "tokens unavailable")
		return
	}
	list, err := a.Accounts.ListMCPTokens(r.Context(), s.ActorID)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "tokens unavailable")
		return
	}
	now := a.now()
	views := make([]mcpTokenView, 0, len(list))
	for _, token := range list {
		view := mcpTokenView{
			ID: token.ID, Name: token.Name, Scopes: token.Scopes,
			CreatedAt: mcpTokenTime(token.CreatedAt), ExpiresAt: mcpTokenTime(token.ExpiresAt),
			Active: token.Active(now, acc.Role) && acc.Status == accounts.StatusActive && acc.TelegramUserID > 0,
		}
		if token.RevokedAt > 0 {
			view.RevokedAt = mcpTokenTime(token.RevokedAt)
		}
		if token.LastUsedAt > 0 {
			view.LastUsedAt = mcpTokenTime(token.LastUsedAt)
		}
		views = append(views, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": views})
}

// createMCPToken issues a scoped bearer token for the authenticated bound
// account. The raw token is returned exactly once in this response.
func (a *AuthService) createMCPToken(w http.ResponseWriter, r *http.Request) {
	s, _, ok := a.AuthorizeSession(w, r, true)
	if !ok {
		return
	}
	var input struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if !decodeRequest(w, r, &input) {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "mcp_token_issue", Outcome: "Denied", Detail: "invalid_request"})
		return
	}
	ttl := a.MCPTokenTTL
	if ttl <= 0 {
		ttl = defaultMCPTokenTTL
	}
	issued, err := a.Accounts.IssueMCPToken(r.Context(), s.ActorID, input.Name, input.Scopes, ttl, a.now())
	if err != nil {
		switch {
		case errors.Is(err, accounts.ErrNotFound):
			writeAuthError(w, http.StatusNotFound, "account_not_found", "account not found")
		case errors.Is(err, accounts.ErrInactive):
			writeAuthError(w, http.StatusForbidden, "forbidden", "account is not active")
		case errors.Is(err, accounts.ErrMCPTelegramRequired):
			writeAuthError(w, http.StatusForbidden, "telegram_required", "telegram binding required")
		case errors.Is(err, accounts.ErrMCPTokenNameInvalid), errors.Is(err, accounts.ErrInvalid),
			errors.Is(err, mcpaccess.ErrInvalidScopes), errors.Is(err, mcpaccess.ErrInvalidRole):
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid token request")
		default:
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "token unavailable")
		}
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         issued.Record.ID,
		"token":      issued.Token,
		"name":       issued.Record.Name,
		"scopes":     issued.Record.Scopes,
		"expires_at": mcpTokenTime(issued.Record.ExpiresAt),
	})
}

// revokeMCPToken revokes one of the authenticated actor's own tokens. A
// missing or foreign token ID returns 404 without revealing which case holds.
func (a *AuthService) revokeMCPToken(w http.ResponseWriter, r *http.Request) {
	s, _, ok := a.AuthorizeSession(w, r, true)
	if !ok {
		return
	}
	tokenID := r.PathValue("id")
	err := a.Accounts.RevokeMCPToken(r.Context(), s.ActorID, tokenID, a.now())
	if err != nil {
		switch {
		case errors.Is(err, accounts.ErrMCPTokenNotFound):
			writeAuthError(w, http.StatusNotFound, "not_found", "token not found")
		case errors.Is(err, accounts.ErrInvalid):
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "mcp_token_revoke", Outcome: "Denied", Detail: "invalid_request"})
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid token id")
		default:
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "token unavailable")
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
