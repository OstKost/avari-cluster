package telegrambot

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type telegramLoginResult struct {
	ActorID string
	Login   string
	Name    string
	Role    string
}

// telegramLoginApprover approves a pending browser sign-in request on the Node
// for the Telegram user who sent /start login_<token>.
type telegramLoginApprover interface {
	ClaimTelegramLogin(context.Context, string, int64) (telegramLoginResult, error)
}

func (a *adminTrust) ClaimTelegramLogin(ctx context.Context, token string, telegramUserID int64) (telegramLoginResult, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 128 || telegramUserID <= 0 {
		return telegramLoginResult{}, newAdminError(nil, "Ссылка входа некорректна. Начните вход снова.")
	}
	body, err := json.Marshal(map[string]any{"token": token, "telegram_user_id": telegramUserID})
	if err != nil {
		return telegramLoginResult{}, newAdminError(err, "Не удалось подготовить подтверждение входа.")
	}
	code, raw, err := a.doHTTP(ctx, http.MethodPost, "/admin/v1/telegram/login/claim", "application/json", body, maxRegistrationResponseBytes)
	if err != nil {
		return telegramLoginResult{}, err
	}
	switch code {
	case http.StatusOK:
	case http.StatusNotFound:
		return telegramLoginResult{}, newAdminError(nil, "Ссылка входа недействительна или уже использована. Начните вход снова.")
	case http.StatusGone:
		return telegramLoginResult{}, newAdminError(nil, "Срок действия ссылки входа истёк. Начните вход снова.")
	case http.StatusForbidden:
		switch operatorErrorCode(raw) {
		case "account_not_bound":
			return telegramLoginResult{}, newAdminError(nil, "Этот Telegram-аккаунт не привязан к учётной записи. Привяжите Telegram в профиле Web ЛК.")
		case "account_not_active":
			return telegramLoginResult{}, newAdminError(nil, "Учётная запись не активна: вход недоступен до одобрения заявки.")
		default:
			return telegramLoginResult{}, newAdminError(nil, "Node отклонил operator mTLS (403). Проверьте сертификат и ключ оператора.")
		}
	case http.StatusUnauthorized:
		return telegramLoginResult{}, newAdminError(nil, "Node отклонил operator mTLS (401). Проверьте сертификат и ключ оператора.")
	case http.StatusBadRequest:
		return telegramLoginResult{}, newAdminError(nil, "Ссылка входа некорректна. Начните вход снова.")
	case http.StatusServiceUnavailable:
		return telegramLoginResult{}, newAdminError(nil, "Node временно недоступен для подтверждения входа (503).")
	default:
		return telegramLoginResult{}, newAdminError(nil, "Node вернул неожиданный HTTP %d при подтверждении входа.", code)
	}
	var out struct {
		Approved bool `json:"approved"`
		Account  struct {
			ActorID string `json:"actor_id"`
			Login   string `json:"login"`
			Name    string `json:"name"`
			Role    string `json:"role"`
		} `json:"account"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || !out.Approved || out.Account.ActorID == "" {
		return telegramLoginResult{}, newAdminError(err, "Node вернул некорректный ответ подтверждения входа.")
	}
	return telegramLoginResult{
		ActorID: out.Account.ActorID,
		Login:   out.Account.Login,
		Name:    out.Account.Name,
		Role:    out.Account.Role,
	}, nil
}

const telegramLoginCallbackMaxToken = 55

func telegramLoginLabel(result telegramLoginResult) (string, string) {
	label := result.Name
	if label == "" {
		label = result.Login
	}
	role := "пользователь"
	if result.Role == "admin" {
		role = "администратор"
	}
	return label, role
}

func telegramLoginSuccessText(result telegramLoginResult) string {
	label, role := telegramLoginLabel(result)
	return "Вход в Avari Cluster подтверждён.\n\nАккаунт: " + label + " (" + role + ").\nВернитесь в браузер — вход выполнится автоматически."
}

func (b *Bot) handleLoginCommand(ctx context.Context, msg *message, rawToken string) {
	if msg.Chat.Type != "private" || msg.From == nil || msg.From.ID <= 0 {
		return
	}
	send := func(text string) {
		if err := b.sendMessage(ctx, map[string]any{
			"chat_id":                  msg.Chat.ID,
			"text":                     text,
			"disable_web_page_preview": true,
		}); err != nil {
			b.logger.Printf("telegram login reply failed: %v", err)
		}
	}
	if b.login == nil {
		send("Вход через бота не настроен на этом сервере. Используйте логин и пароль или passkey.")
		return
	}
	token := rawToken
	if fields := strings.Fields(rawToken); len(fields) > 0 {
		token = fields[0]
	}
	if !linkTokenPattern.MatchString(token) || len(token) > telegramLoginCallbackMaxToken {
		send("Ссылка входа некорректна. Начните вход снова.")
		return
	}
	keyboard := inlineKeyboard{InlineKeyboard: [][]inlineButton{{
		{Text: "Подтвердить вход", CallbackData: "login:ok:" + token},
		{Text: "Отмена", CallbackData: "login:no"},
	}}}
	if err := b.sendMessage(ctx, map[string]any{
		"chat_id":                  msg.Chat.ID,
		"text":                     "Подтвердите вход в Avari Cluster.\n\nНажмите «Подтвердить вход», чтобы разрешить вход в браузере. Если вы не начинали вход, нажмите «Отмена».",
		"disable_web_page_preview": true,
		"reply_markup":             keyboard,
	}); err != nil {
		b.logger.Printf("telegram login prompt failed: %v", err)
		return
	}
	b.logger.Printf("telegram login prompt sent user_id=%d", msg.From.ID)
}

func (b *Bot) handleLoginCallbackQuery(ctx context.Context, cq *callbackQuery) {
	if cq == nil || cq.ID == "" || len(cq.ID) > 256 {
		return
	}
	var userID, chatID, messageID int64
	chatType := ""
	if cq.From != nil {
		userID = cq.From.ID
	}
	if cq.Message != nil {
		messageID = cq.Message.MessageID
		chatID = cq.Message.Chat.ID
		chatType = cq.Message.Chat.Type
	}
	if userID <= 0 || cq.Message == nil || chatType != "private" || chatID == 0 || messageID == 0 {
		b.answerCallbackQuery(ctx, cq.ID, "Некорректное действие.")
		return
	}
	if cq.Data == "login:no" {
		b.answerCallbackQuery(ctx, cq.ID, "Вход отменён")
		b.replaceCallbackMessage(ctx, chatID, messageID, "Вход в Avari Cluster отменён. Браузер не получит сессию.")
		b.logger.Printf("telegram login cancelled user_id=%d", userID)
		return
	}
	if !strings.HasPrefix(cq.Data, "login:ok:") {
		b.answerCallbackQuery(ctx, cq.ID, "Некорректное действие.")
		return
	}
	token := strings.TrimPrefix(cq.Data, "login:ok:")
	if b.login == nil || !linkTokenPattern.MatchString(token) || len(token) > telegramLoginCallbackMaxToken {
		b.answerCallbackQuery(ctx, cq.ID, "Вход через бота не подключён.")
		b.replaceCallbackMessage(ctx, chatID, messageID, "Вход через бота не настроен на этом сервере. Используйте логин и пароль или passkey.")
		return
	}
	result, err := b.login.ClaimTelegramLogin(ctx, token, userID)
	if err != nil {
		b.answerCallbackQuery(ctx, cq.ID, "Не удалось подтвердить вход")
		b.replaceCallbackMessage(ctx, chatID, messageID, "❌ Не удалось подтвердить вход.\n\n"+publicAdminErrorMessage(err))
		b.logger.Printf("telegram login claim failed user_id=%d", userID)
		return
	}
	b.answerCallbackQuery(ctx, cq.ID, "Вход подтверждён")
	b.replaceCallbackMessage(ctx, chatID, messageID, telegramLoginSuccessText(result))
	b.logger.Printf("telegram login handled user_id=%d actor_id=%s", userID, result.ActorID)
}
