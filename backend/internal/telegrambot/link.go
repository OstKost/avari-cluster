package telegrambot

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

var linkTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{20,128}$`)

type telegramLinkResult struct {
	ActorID string
	Login   string
	Name    string
	Role    string
}

// telegramLinkClaimer claims a one-time deep-link token on the Node for the
// Telegram user who sent /start link_<token>.
type telegramLinkClaimer interface {
	ClaimTelegramLink(context.Context, string, int64) (telegramLinkResult, error)
}

func (a *adminTrust) ClaimTelegramLink(ctx context.Context, token string, telegramUserID int64) (telegramLinkResult, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 128 || telegramUserID <= 0 {
		return telegramLinkResult{}, newAdminError(nil, "Ссылка привязки некорректна. Получите новую ссылку в Web ЛК.")
	}
	body, err := json.Marshal(map[string]any{"token": token, "telegram_user_id": telegramUserID})
	if err != nil {
		return telegramLinkResult{}, newAdminError(err, "Не удалось подготовить запрос привязки.")
	}
	code, raw, err := a.doHTTP(ctx, http.MethodPost, "/admin/v1/telegram/link/claim", "application/json", body, maxRegistrationResponseBytes)
	if err != nil {
		return telegramLinkResult{}, err
	}
	switch code {
	case http.StatusOK:
	case http.StatusNotFound:
		return telegramLinkResult{}, newAdminError(nil, "Ссылка привязки недействительна или уже использована. Получите новую ссылку в Web ЛК.")
	case http.StatusGone:
		return telegramLinkResult{}, newAdminError(nil, "Срок действия ссылки привязки истёк. Получите новую ссылку в Web ЛК.")
	case http.StatusConflict:
		if operatorErrorCode(raw) == "telegram_already_linked" {
			return telegramLinkResult{}, newAdminError(nil, "Этот Telegram-аккаунт уже привязан к другой учётной записи.")
		}
		return telegramLinkResult{}, newAdminError(nil, "Учётная запись уже привязана к другому Telegram-аккаунту. Смена привязки выполняется администратором.")
	case http.StatusForbidden:
		if operatorErrorCode(raw) == "account_not_active" {
			return telegramLinkResult{}, newAdminError(nil, "Учётная запись не активна: привязка недоступна до одобрения заявки.")
		}
		return telegramLinkResult{}, newAdminError(nil, "Node отклонил operator mTLS (403). Проверьте сертификат и ключ оператора.")
	case http.StatusUnauthorized:
		return telegramLinkResult{}, newAdminError(nil, "Node отклонил operator mTLS (401). Проверьте сертификат и ключ оператора.")
	case http.StatusBadRequest:
		return telegramLinkResult{}, newAdminError(nil, "Ссылка привязки некорректна. Получите новую ссылку в Web ЛК.")
	case http.StatusServiceUnavailable:
		return telegramLinkResult{}, newAdminError(nil, "Node временно недоступен для привязки Telegram (503).")
	default:
		return telegramLinkResult{}, newAdminError(nil, "Node вернул неожиданный HTTP %d при привязке Telegram.", code)
	}
	var out struct {
		TelegramBound bool `json:"telegram_bound"`
		Account       struct {
			ActorID string `json:"actor_id"`
			Login   string `json:"login"`
			Name    string `json:"name"`
			Role    string `json:"role"`
		} `json:"account"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || !out.TelegramBound || out.Account.ActorID == "" {
		return telegramLinkResult{}, newAdminError(err, "Node вернул некорректный ответ привязки Telegram.")
	}
	return telegramLinkResult{
		ActorID: out.Account.ActorID,
		Login:   out.Account.Login,
		Name:    out.Account.Name,
		Role:    out.Account.Role,
	}, nil
}
