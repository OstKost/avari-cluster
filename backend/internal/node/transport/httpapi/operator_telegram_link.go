package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
)

type operatorTelegramLinkClaim struct {
	Token          string `json:"token"`
	TelegramUserID int64  `json:"telegram_user_id"`
}

// RegisterOperatorTelegramLink mounts the operator mTLS endpoint used by
// avari-bot to claim a one-time deep-link token received from Telegram. The
// bot proves that the Telegram user ID came from a Telegram update; sessions
// are not accepted on this route.
func RegisterOperatorTelegramLink(mux *http.ServeMux, auth *AuthService, operatorAllowed func(*http.Request) bool) error {
	if mux == nil || auth == nil || auth.Accounts == nil || operatorAllowed == nil {
		return errors.New("operator telegram link dependencies are required")
	}
	mux.HandleFunc("POST /admin/v1/telegram/link/claim", func(w http.ResponseWriter, r *http.Request) {
		if !operatorAllowed(r) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "operator mTLS required")
			return
		}
		var input operatorTelegramLinkClaim
		if !decodeRequest(w, r, &input) {
			return
		}
		input.Token = strings.TrimSpace(input.Token)
		if input.Token == "" || len(input.Token) > 128 || input.TelegramUserID <= 0 {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid telegram link claim")
			return
		}
		acc, err := auth.Accounts.ClaimTelegramLinkToken(r.Context(), input.Token, input.TelegramUserID, auth.now())
		if err != nil {
			detail := "invalid_token"
			status, code := http.StatusNotFound, "link_token_invalid"
			switch {
			case errors.Is(err, accounts.ErrLinkTokenExpired):
				detail, status, code = "expired", http.StatusGone, "link_token_expired"
			case errors.Is(err, accounts.ErrLinkTokenInvalid):
			case errors.Is(err, accounts.ErrInactive):
				detail, status, code = "inactive", http.StatusForbidden, "account_not_active"
			case errors.Is(err, accounts.ErrTelegramAlreadyBound):
				detail, status, code = "already_bound", http.StatusConflict, "telegram_already_bound"
			case errors.Is(err, accounts.ErrTelegramAlreadyLinked):
				detail, status, code = "already_linked", http.StatusConflict, "telegram_already_linked"
			case errors.Is(err, accounts.ErrNotFound):
				detail, status, code = "not_found", http.StatusNotFound, "account_not_found"
			default:
				writeAuthError(w, http.StatusInternalServerError, "unavailable", "telegram link failed")
				return
			}
			_ = auth.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "telegram_link", Outcome: "Denied", Detail: detail})
			writeAuthError(w, status, code, "telegram link failed")
			return
		}
		_ = auth.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "telegram_link", Outcome: "Allowed", Detail: "bot_deep_link"})
		writeJSON(w, http.StatusOK, map[string]any{
			"telegram_bound": true,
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
