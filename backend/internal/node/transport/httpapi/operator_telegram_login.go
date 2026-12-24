package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
)

type operatorTelegramLoginClaim struct {
	Token          string `json:"token"`
	TelegramUserID int64  `json:"telegram_user_id"`
}

// RegisterOperatorTelegramLogin mounts the operator mTLS endpoint used by
// avari-bot to approve the browser sign-in request it received through
// /start login_<token>. The bot proves the Telegram user id came from a
// Telegram update; sessions are not accepted on this route.
func RegisterOperatorTelegramLogin(mux *http.ServeMux, auth *AuthService, operatorAllowed func(*http.Request) bool) error {
	if mux == nil || auth == nil || auth.Accounts == nil || operatorAllowed == nil {
		return errors.New("operator telegram login dependencies are required")
	}
	mux.HandleFunc("POST /admin/v1/telegram/login/claim", func(w http.ResponseWriter, r *http.Request) {
		if !operatorAllowed(r) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "operator mTLS required")
			return
		}
		var input operatorTelegramLoginClaim
		if !decodeRequest(w, r, &input) {
			return
		}
		input.Token = strings.TrimSpace(input.Token)
		if input.Token == "" || len(input.Token) > 128 || input.TelegramUserID <= 0 {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid telegram login claim")
			return
		}
		acc, err := auth.Accounts.ClaimTelegramLoginToken(r.Context(), input.Token, input.TelegramUserID, auth.now())
		if err != nil {
			detail := "invalid_token"
			status, code := http.StatusNotFound, "login_token_invalid"
			switch {
			case errors.Is(err, accounts.ErrLoginTokenExpired):
				detail, status, code = "expired", http.StatusGone, "login_token_expired"
			case errors.Is(err, accounts.ErrLoginTokenInvalid):
			case errors.Is(err, accounts.ErrInactive):
				detail, status, code = "inactive", http.StatusForbidden, "account_not_active"
			case errors.Is(err, accounts.ErrNotFound):
				detail, status, code = "not_bound", http.StatusForbidden, "account_not_bound"
			default:
				writeAuthError(w, http.StatusInternalServerError, "unavailable", "telegram login failed")
				return
			}
			_ = auth.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "telegram_bot_login", Outcome: "Denied", Detail: detail})
			writeAuthError(w, status, code, "telegram login failed")
			return
		}
		_ = auth.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "telegram_bot_login", Outcome: "Allowed", Detail: "bot_confirmed"})
		writeJSON(w, http.StatusOK, map[string]any{
			"approved": true,
			"account": map[string]string{
				"actor_id": acc.ActorID,
				"login":    acc.Login,
				"name":     acc.DisplayName,
				"role":     acc.Role,
			},
		})
	})
	return nil
}
