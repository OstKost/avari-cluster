package telegrambot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxMCPPendingConfirmations = 50
	maxMCPPendingListBytes     = 128 << 10
	maxMCPDecisionBytes        = 64 << 10
	mcpCallbackDataMaxBytes    = 64
)

type pendingMCPConfirmation struct {
	ID             string `json:"id"`
	TelegramUserID int64  `json:"telegram_user_id"`
	Tool           string `json:"tool"`
	Summary        string `json:"summary"`
	ExpiresAt      string `json:"expires_at"`
	CreatedAt      string `json:"created_at"`
}

type mcpDecisionResult struct {
	ActionID    string          `json:"action_id"`
	OperationID string          `json:"operation_id"`
	Status      string          `json:"status"`
	Result      json.RawMessage `json:"result,omitempty"`
}

// mcpConfirmationService is the internal operator mTLS API used by the bot to
// notify and confirm pending MCP write actions. It never sees MCP tokens.
type mcpConfirmationService interface {
	ListPendingMCPConfirmations(context.Context) ([]pendingMCPConfirmation, error)
	MarkMCPConfirmationNotified(context.Context, string) error
	DecideMCPConfirmation(context.Context, string, string, int64) (mcpDecisionResult, error)
}

func validMCPActionID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' {
			continue
		}
		return false
	}
	return true
}

func (a *adminTrust) ListPendingMCPConfirmations(ctx context.Context) ([]pendingMCPConfirmation, error) {
	code, raw, err := a.doHTTP(ctx, http.MethodGet, "/admin/v1/mcp/confirmations/pending", "", nil, maxMCPPendingListBytes)
	if err != nil {
		return nil, err
	}
	if code == http.StatusForbidden || code == http.StatusUnauthorized {
		return nil, newAdminError(nil, "Node отклонил operator mTLS (%d). Проверьте сертификат и ключ оператора.", code)
	}
	if code != http.StatusOK {
		return nil, newAdminError(nil, "Node вернул HTTP %d при запросе подтверждений.", code)
	}
	var out struct {
		Confirmations []pendingMCPConfirmation `json:"confirmations"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Confirmations) > maxMCPPendingConfirmations {
		return nil, newAdminError(err, "Node вернул некорректный список подтверждений.")
	}
	for _, item := range out.Confirmations {
		if !validMCPActionID(item.ID) || item.TelegramUserID <= 0 || len(item.Tool) > 128 || len(item.Summary) > 512 {
			return nil, newAdminError(nil, "Node вернул некорректное подтверждение.")
		}
	}
	if out.Confirmations == nil {
		out.Confirmations = []pendingMCPConfirmation{}
	}
	return out.Confirmations, nil
}

func (a *adminTrust) MarkMCPConfirmationNotified(ctx context.Context, actionID string) error {
	if !validMCPActionID(actionID) {
		return newAdminError(nil, "Некорректный идентификатор подтверждения.")
	}
	path := "/admin/v1/mcp/confirmations/" + url.PathEscape(actionID) + "/notified"
	code, raw, err := a.doHTTP(ctx, http.MethodPost, path, "", nil, maxSmallResponseBytes)
	if err != nil {
		return err
	}
	switch code {
	case http.StatusNoContent:
		return nil
	case http.StatusNotFound:
		return newAdminError(nil, "Подтверждение не найдено.")
	case http.StatusGone:
		return newAdminError(nil, "Срок подтверждения истёк.")
	case http.StatusConflict:
		return newAdminError(nil, "Подтверждение уже обработано.")
	case http.StatusForbidden, http.StatusUnauthorized:
		return newAdminError(nil, "Node отклонил operator mTLS (%d). Проверьте сертификат и ключ оператора.", code)
	default:
		if operatorErrorCode(raw) == "forbidden" {
			return newAdminError(nil, "Node отклонил operator mTLS (%d).", code)
		}
		return newAdminError(nil, "Node вернул HTTP %d при отметке подтверждения.", code)
	}
}

func (a *adminTrust) DecideMCPConfirmation(ctx context.Context, actionID, decision string, telegramUserID int64) (mcpDecisionResult, error) {
	if !validMCPActionID(actionID) {
		return mcpDecisionResult{}, newAdminError(nil, "Некорректный идентификатор подтверждения.")
	}
	if decision != "approve" && decision != "reject" {
		return mcpDecisionResult{}, newAdminError(nil, "Некорректное решение по подтверждению.")
	}
	if telegramUserID <= 0 {
		return mcpDecisionResult{}, newAdminError(nil, "Не удалось определить Telegram-пользователя.")
	}
	body, err := json.Marshal(map[string]any{"decision": decision, "telegram_user_id": telegramUserID})
	if err != nil {
		return mcpDecisionResult{}, newAdminError(err, "Не удалось подготовить запрос подтверждения.")
	}
	path := "/admin/v1/mcp/confirmations/" + url.PathEscape(actionID) + "/decision"
	code, raw, err := a.doHTTP(ctx, http.MethodPost, path, "application/json", body, maxMCPDecisionBytes)
	if err != nil {
		return mcpDecisionResult{}, err
	}
	switch code {
	case http.StatusOK:
	case http.StatusBadRequest:
		return mcpDecisionResult{}, newAdminError(nil, "Некорректное подтверждение.")
	case http.StatusUnauthorized:
		return mcpDecisionResult{}, newAdminError(nil, "Node отклонил operator mTLS (401). Проверьте сертификат и ключ оператора.")
	case http.StatusForbidden:
		if operatorErrorCode(raw) == "stale_trust" {
			return mcpDecisionResult{}, newAdminError(nil, "Trust checkpoint устарел. Обновите его через Admin (Trust) или offline CLI и повторите действие.")
		}
		return mcpDecisionResult{}, newAdminError(nil, "Действие отклонено: подтверждение недоступно для этого Telegram-пользователя или токен отозван.")
	case http.StatusNotFound:
		return mcpDecisionResult{}, newAdminError(nil, "Действие не найдено.")
	case http.StatusConflict:
		return mcpDecisionResult{}, newAdminError(nil, "Действие уже обработано или конфликтует с текущим состоянием.")
	case http.StatusGone:
		return mcpDecisionResult{}, newAdminError(nil, "Срок подтверждения истёк.")
	case http.StatusServiceUnavailable:
		return mcpDecisionResult{}, newAdminError(nil, "Node временно недоступен (503).")
	default:
		return mcpDecisionResult{}, newAdminError(nil, "Node вернул неожиданный HTTP %d при подтверждении.", code)
	}
	var out mcpDecisionResult
	if err := json.Unmarshal(raw, &out); err != nil || out.ActionID != actionID || len(out.OperationID) > 128 || len(out.Status) > 32 {
		return mcpDecisionResult{}, newAdminError(err, "Node вернул некорректный ответ подтверждения.")
	}
	switch out.Status {
	case "accepted", "applied", "rejected", "failed":
	default:
		return mcpDecisionResult{}, newAdminError(nil, "Node вернул неизвестный статус подтверждения.")
	}
	return out, nil
}

func (b *Bot) runMCPConfirmationPolling(ctx context.Context) {
	interval := 2 * time.Second
	if b.cfg.MCP != nil && b.cfg.MCP.pollInterval > 0 {
		interval = b.cfg.MCP.pollInterval
	}
	for {
		if ctx.Err() != nil {
			return
		}
		b.pollMCPConfirmationsOnce(ctx)
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (b *Bot) pollMCPConfirmationsOnce(ctx context.Context) {
	if b.mcp == nil || ctx.Err() != nil {
		return
	}
	list, err := b.mcp.ListPendingMCPConfirmations(ctx)
	if err != nil {
		if ctx.Err() == nil {
			b.logger.Printf("telegram mcp confirmation poll failed: %s", publicAdminErrorMessage(err))
		}
		return
	}
	for _, item := range list {
		if ctx.Err() != nil {
			return
		}
		if !validMCPActionID(item.ID) || item.TelegramUserID <= 0 {
			continue
		}
		confirmData := "mcp:" + item.ID + ":a"
		rejectData := "mcp:" + item.ID + ":r"
		if len(confirmData) > mcpCallbackDataMaxBytes || len(rejectData) > mcpCallbackDataMaxBytes {
			b.logger.Printf("telegram mcp confirmation skipped action_id=%s reason=callback_data_too_long", sanitizeAdminText(item.ID, 64))
			continue
		}
		if b.mcpAlreadySent(item.ID) {
			continue
		}
		keyboard := inlineKeyboard{InlineKeyboard: [][]inlineButton{{
			{Text: "✅ Подтвердить", CallbackData: confirmData},
			{Text: "❌ Отклонить", CallbackData: rejectData},
		}}}
		payload := map[string]any{
			"chat_id":                  item.TelegramUserID,
			"text":                     mcpConfirmationMessage(item),
			"disable_web_page_preview": true,
			"reply_markup":             keyboard,
		}
		if err := b.sendMessage(ctx, payload); err != nil {
			b.logger.Printf("telegram mcp confirmation send failed action_id=%s: %s", sanitizeAdminText(item.ID, 64), publicAdminErrorMessage(err))
			continue
		}
		b.markMCPSent(item.ID)
		if err := b.mcp.MarkMCPConfirmationNotified(ctx, item.ID); err != nil {
			b.logger.Printf("telegram mcp confirmation notify mark failed action_id=%s: %s", sanitizeAdminText(item.ID, 64), publicAdminErrorMessage(err))
		}
		b.logger.Printf("telegram mcp confirmation sent action_id=%s tool=%s user_id=%d", sanitizeAdminText(item.ID, 64), sanitizeAdminText(item.Tool, 64), item.TelegramUserID)
	}
}

func mcpConfirmationMessage(item pendingMCPConfirmation) string {
	tool := sanitizeAdminText(item.Tool, 64)
	if tool == "" {
		tool = "mcp"
	}
	summary := sanitizeAdminText(item.Summary, 400)
	if summary == "" {
		summary = "без описания"
	}
	actionID := sanitizeAdminText(item.ID, 128)
	expires := sanitizeAdminText(item.ExpiresAt, 40)
	var text strings.Builder
	text.WriteString("🔐 Требуется подтверждение MCP-действия\n\n")
	text.WriteString("Инструмент: " + tool + "\n")
	text.WriteString("Описание: " + summary + "\n")
	text.WriteString("ID действия: " + actionID)
	if expires != "" {
		text.WriteString("\nДействует до: " + expires)
	}
	text.WriteString("\n\nПодтвердите или отклоните действие кнопками ниже.")
	return text.String()
}

func (b *Bot) mcpAlreadySent(actionID string) bool {
	b.mcpSeenMu.Lock()
	defer b.mcpSeenMu.Unlock()
	if b.mcpSeen == nil {
		return false
	}
	_, ok := b.mcpSeen[actionID]
	return ok
}

func (b *Bot) markMCPSent(actionID string) {
	b.mcpSeenMu.Lock()
	defer b.mcpSeenMu.Unlock()
	if b.mcpSeen == nil || len(b.mcpSeen) > 2048 {
		b.mcpSeen = map[string]struct{}{}
	}
	b.mcpSeen[actionID] = struct{}{}
}

func parseMCPCallbackData(data string) (actionID, decision string, ok bool) {
	if len(data) < 8 || len(data) > 200 {
		return "", "", false
	}
	parts := strings.Split(data, ":")
	if len(parts) != 3 || parts[0] != "mcp" || !validMCPActionID(parts[1]) {
		return "", "", false
	}
	switch parts[2] {
	case "a":
		return parts[1], "approve", true
	case "r":
		return parts[1], "reject", true
	default:
		return "", "", false
	}
}

func (b *Bot) handleCallbackQuery(ctx context.Context, cq *callbackQuery) {
	if cq == nil || cq.ID == "" || len(cq.ID) > 256 {
		return
	}
	if !strings.HasPrefix(cq.Data, "mcp:") {
		return
	}
	var userID, chatID int64
	chatType := ""
	var messageID int64
	if cq.From != nil {
		userID = cq.From.ID
	}
	if cq.Message != nil {
		messageID = cq.Message.MessageID
		chatID = cq.Message.Chat.ID
		chatType = cq.Message.Chat.Type
	}
	actionID, decision, ok := parseMCPCallbackData(cq.Data)
	if !ok || userID <= 0 || chatType != "private" || chatID == 0 || cq.Message == nil {
		b.answerCallbackQuery(ctx, cq.ID, "Некорректное действие.")
		b.logger.Printf("telegram mcp callback denied user_id=%d reason=invalid_callback", userID)
		return
	}
	if b.mcp == nil {
		b.answerCallbackQuery(ctx, cq.ID, "Подтверждения не подключены.")
		b.logger.Printf("telegram mcp callback denied action_id=%s user_id=%d reason=mcp_disabled", actionID, userID)
		return
	}
	result, err := b.mcp.DecideMCPConfirmation(ctx, actionID, decision, userID)
	if err != nil {
		reason := publicAdminErrorMessage(err)
		b.answerCallbackQuery(ctx, cq.ID, sanitizeAdminText(reason, 180))
		b.replaceCallbackMessage(ctx, chatID, messageID, "❌ Не удалось выполнить действие: "+reason)
		b.logger.Printf("telegram mcp confirmation failed action_id=%s user_id=%d decision=%s reason=%q", actionID, userID, decision, sanitizeAdminText(reason, 200))
		return
	}
	replyText := mcpDecisionReply(actionID, decision, result)
	short := "Готово"
	if decision == "reject" || result.Status == "rejected" {
		short = "Отклонено"
	} else if result.Status == "accepted" || result.Status == "applied" {
		short = "Подтверждено"
	}
	b.answerCallbackQuery(ctx, cq.ID, short)
	b.replaceCallbackMessage(ctx, chatID, messageID, replyText)
	b.logger.Printf("telegram mcp confirmation handled action_id=%s operation_id=%s user_id=%d decision=%s status=%s",
		actionID, sanitizeAdminText(result.OperationID, 128), userID, decision, sanitizeAdminText(result.Status, 32))
}

func mcpDecisionReply(actionID, decision string, result mcpDecisionResult) string {
	opID := sanitizeAdminText(result.OperationID, 128)
	if opID == "" {
		opID = sanitizeAdminText(result.ActionID, 128)
	}
	switch result.Status {
	case "accepted":
		return "✅ Подтверждено: операция " + opID + " принята и поставлена в очередь."
	case "applied":
		return "✅ Подтверждено: операция " + opID + " применена."
	case "rejected":
		return "❌ Отклонено: действие " + sanitizeAdminText(actionID, 128) + " не выполнялось."
	case "failed":
		return "⚠️ Действие не выполнено: операция " + opID + " завершилась ошибкой."
	default:
		return "✅ Действие " + sanitizeAdminText(actionID, 128) + " обработано."
	}
}

func (b *Bot) answerCallbackQuery(ctx context.Context, callbackID, text string) {
	payload := map[string]any{
		"callback_query_id": callbackID,
		"text":              sanitizeAdminText(text, 200),
	}
	if err := b.call(ctx, "answerCallbackQuery", payload, nil, defaultRequestTime); err != nil {
		b.logger.Printf("telegram answerCallbackQuery failed: %v", err)
	}
}

func (b *Bot) replaceCallbackMessage(ctx context.Context, chatID, messageID int64, text string) {
	if chatID == 0 || messageID == 0 {
		return
	}
	payload := map[string]any{
		"chat_id":                  chatID,
		"message_id":               messageID,
		"text":                     text,
		"disable_web_page_preview": true,
		"reply_markup":             inlineKeyboard{InlineKeyboard: [][]inlineButton{}},
	}
	if err := b.call(ctx, "editMessageText", payload, nil, defaultRequestTime); err != nil {
		// Fall back to a new safe reply when message editing is unavailable.
		if sendErr := b.sendMessage(ctx, map[string]any{
			"chat_id":                  chatID,
			"text":                     text,
			"disable_web_page_preview": true,
		}); sendErr != nil {
			b.logger.Printf("telegram callback reply failed: %v", sendErr)
		}
	}
}
