package telegrambot

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
)

func (b *Bot) handleAdminCommand(ctx context.Context, msg *message, command, args string) {
	if b.cfg.Admin == nil || b.admin == nil {
		return
	}
	var userID int64
	if msg.From != nil {
		userID = msg.From.ID
	}
	if msg.Chat.Type != "private" || userID == 0 || !b.cfg.Admin.allowsUser(userID) {
		if msg.Chat.Type == "private" && userID != 0 {
			b.sendAdminReply(ctx, msg.Chat.ID, "Команда доступна только администратору Avari Cluster.")
		}
		b.logger.Printf("telegram admin command denied command=%s user_id=%d chat_id=%d", command, userID, msg.Chat.ID)
		return
	}
	switch command {
	case "trust":
		status, err := b.admin.Status(ctx)
		if err != nil {
			reason := publicAdminErrorMessage(err)
			b.sendAdminReply(ctx, msg.Chat.ID, "❌ Не удалось проверить trust: "+reason)
			b.logger.Printf("telegram admin command failed command=trust user_id=%d reason=%q", userID, reason)
			return
		}
		var text strings.Builder
		if status.Fresh {
			text.WriteString("✅ Trust: fresh.\n")
		} else {
			text.WriteString("⚠️ Trust: stale.\n")
		}
		text.WriteString("Кластер: " + b.cfg.Admin.Cluster + "\n")
		text.WriteString("Node: " + b.cfg.Admin.NodeID + "\n")
		if !status.Fresh {
			text.WriteString("\nОбновите checkpoint командой /trust_refresh.")
		}
		b.sendAdminReply(ctx, msg.Chat.ID, text.String())
		b.logger.Printf("telegram admin command handled command=trust user_id=%d fresh=%t", userID, status.Fresh)
	case "trust_refresh":
		result, err := b.admin.Refresh(ctx)
		if err != nil {
			reason := publicAdminErrorMessage(err)
			b.sendAdminReply(ctx, msg.Chat.ID, "❌ Не удалось обновить trust: "+reason)
			b.logger.Printf("telegram admin command failed command=trust_refresh user_id=%d reason=%q", userID, reason)
			return
		}
		cluster := result.Cluster
		if cluster == "" {
			cluster = b.cfg.Admin.Cluster
		}
		nodeID := result.NodeID
		if nodeID == "" {
			nodeID = b.cfg.Admin.NodeID
		}
		ttl := result.TTL
		if ttl <= 0 {
			ttl = time.Duration(b.cfg.Admin.CheckpointTTLSeconds) * time.Second
		}
		expires := result.ExpiresAt.UTC().Format(time.RFC3339)
		text := fmt.Sprintf("✅ Trust checkpoint обновлён и принят Node.\nКластер: %s\nNode: %s\nСобытий grants синхронизировано: %d\nДействует до: %s (TTL %s)\n\nПроверить: /trust",
			cluster, nodeID, result.Events, expires, ttl.String())
		b.sendAdminReply(ctx, msg.Chat.ID, text)
		b.logger.Printf("telegram admin command handled command=trust_refresh user_id=%d events=%d", userID, result.Events)
	case "requests":
		b.handleAdminRequests(ctx, msg, userID)
	case "approve", "reject":
		b.handleAdminDecision(ctx, msg, userID, command, args)
	}
}

func (b *Bot) handleAdminRequests(ctx context.Context, msg *message, userID int64) {
	all, err := b.admin.ListRegistrations(ctx)
	if err != nil {
		reason := publicAdminErrorMessage(err)
		b.sendAdminReply(ctx, msg.Chat.ID, "❌ Не удалось получить заявки: "+reason)
		b.logger.Printf("telegram admin command failed command=requests user_id=%d reason=%q", userID, reason)
		return
	}
	pending := pendingRegistrations(all)
	if len(pending) == 0 {
		b.sendAdminReply(ctx, msg.Chat.ID, "Нет заявок, ожидающих одобрения.")
		b.logger.Printf("telegram admin command handled command=requests user_id=%d pending=0", userID)
		return
	}
	const maxShown = 10
	shown := len(pending)
	if shown > maxShown {
		shown = maxShown
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Заявки на регистрацию: ожидают %d.\n", len(pending))
	for i := 0; i < shown; i++ {
		item := pending[i]
		fmt.Fprintf(&text, "\n%d. %s\nID: %s\nСоздана: %s", i+1, registrationDisplay(item), item.ID, sanitizeAdminText(item.CreatedAt, 40))
	}
	if len(pending) > shown {
		fmt.Fprintf(&text, "\n\n… и ещё %d заявок.", len(pending)-shown)
	}
	text.WriteString("\n\nОдобрить: /approve <ID>\nОтклонить: /reject <ID> <причина>")
	b.sendAdminReply(ctx, msg.Chat.ID, text.String())
	b.logger.Printf("telegram admin command handled command=requests user_id=%d pending=%d", userID, len(pending))
}

func (b *Bot) handleAdminDecision(ctx context.Context, msg *message, userID int64, decision, args string) {
	args = strings.TrimSpace(args)
	var requestIDArg, reason string
	if decision == "approve" {
		fields := strings.Fields(args)
		if len(fields) != 1 {
			b.sendAdminReply(ctx, msg.Chat.ID, "Использование: /approve <ID заявки>")
			return
		}
		requestIDArg = fields[0]
	} else {
		if index := strings.IndexAny(args, " \t\r\n"); index >= 0 {
			requestIDArg = args[:index]
			reason = strings.TrimSpace(args[index:])
		}
		if requestIDArg == "" || reason == "" {
			b.sendAdminReply(ctx, msg.Chat.ID, "Использование: /reject <ID заявки> <причина>")
			return
		}
		if len(reason) > 512 {
			b.sendAdminReply(ctx, msg.Chat.ID, "Причина отклонения слишком длинная (максимум 512 байт).")
			return
		}
	}
	req, err := b.resolvePendingRequest(ctx, requestIDArg)
	if err != nil {
		reasonText := publicAdminErrorMessage(err)
		b.sendAdminReply(ctx, msg.Chat.ID, "❌ Не удалось найти заявку: "+reasonText)
		b.logger.Printf("telegram admin command failed command=%s user_id=%d phase=resolve reason=%q", decision, userID, reasonText)
		return
	}
	if _, err := b.admin.Refresh(ctx); err != nil {
		reasonText := publicAdminErrorMessage(err)
		b.sendAdminReply(ctx, msg.Chat.ID, "❌ Не удалось обновить trust перед решением по заявке: "+reasonText)
		b.logger.Printf("telegram admin command failed command=%s user_id=%d phase=refresh_before reason=%q", decision, userID, reasonText)
		return
	}
	actor := fmt.Sprintf("telegram:%d", userID)
	decided, err := b.admin.DecideRegistration(ctx, req.ID, decision, reason, actor)
	if err != nil {
		reasonText := publicAdminErrorMessage(err)
		action := "одобрить"
		if decision == "reject" {
			action = "отклонить"
		}
		b.sendAdminReply(ctx, msg.Chat.ID, "❌ Не удалось "+action+" заявку: "+reasonText)
		b.logger.Printf("telegram admin command failed command=%s user_id=%d phase=decide reason=%q", decision, userID, reasonText)
		return
	}
	login := firstNonEmpty(decided.Username, req.Username)
	name := firstNonEmpty(decided.Name, req.Name)
	var text strings.Builder
	if decision == "approve" {
		text.WriteString("✅ Заявка одобрена. Пользователь активирован с ролью user.\n")
	} else {
		text.WriteString("✅ Заявка отклонена.\n")
	}
	if value := sanitizeAdminText(login, 128); value != "" {
		fmt.Fprintf(&text, "Логин: %s\n", value)
	}
	if value := sanitizeAdminText(name, 128); value != "" {
		fmt.Fprintf(&text, "Имя: %s\n", value)
	}
	fmt.Fprintf(&text, "ID: %s", decided.ID)
	if decision == "reject" {
		fmt.Fprintf(&text, "\nПричина: %s", sanitizeAdminText(reason, 256))
	}
	if decision == "approve" {
		result, err := b.admin.Refresh(ctx)
		if err != nil {
			reasonText := publicAdminErrorMessage(err)
			fmt.Fprintf(&text, "\n\n⚠️ Trust checkpoint не обновлён автоматически: %s\nВыполните /trust_refresh перед следующим критическим действием.", reasonText)
			b.logger.Printf("telegram admin command failed command=approve user_id=%d phase=refresh_after reason=%q", userID, reasonText)
		} else {
			ttl := result.TTL
			if ttl <= 0 {
				ttl = time.Duration(b.cfg.Admin.CheckpointTTLSeconds) * time.Second
			}
			fmt.Fprintf(&text, "\n\n✅ Trust checkpoint обновлён: событий grants %d, действует до %s (TTL %s).",
				result.Events, result.ExpiresAt.UTC().Format(time.RFC3339), ttl.String())
		}
	}
	b.sendAdminReply(ctx, msg.Chat.ID, text.String())
	b.logger.Printf("telegram admin command handled command=%s user_id=%d request_id=%s", decision, userID, decided.ID)
}

func (b *Bot) resolvePendingRequest(ctx context.Context, prefix string) (registrationRequest, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || len(prefix) > 128 {
		return registrationRequest{}, newAdminError(nil, "Укажите ID заявки.")
	}
	all, err := b.admin.ListRegistrations(ctx)
	if err != nil {
		return registrationRequest{}, err
	}
	needle := strings.ToLower(prefix)
	var matches []registrationRequest
	for _, item := range pendingRegistrations(all) {
		if strings.EqualFold(item.ID, prefix) {
			return item, nil
		}
		if strings.HasPrefix(strings.ToLower(item.ID), needle) {
			matches = append(matches, item)
		}
	}
	switch len(matches) {
	case 0:
		return registrationRequest{}, newAdminError(nil, "Заявка не найдена среди ожидающих одобрения.")
	case 1:
		return matches[0], nil
	default:
		ids := make([]string, 0, 3)
		for _, item := range matches {
			ids = append(ids, item.ID)
			if len(ids) == 3 {
				break
			}
		}
		return registrationRequest{}, newAdminError(nil, "Найдено несколько заявок с таким префиксом (%s). Укажите более длинный ID.", strings.Join(ids, ", "))
	}
}

func pendingRegistrations(all []registrationRequest) []registrationRequest {
	out := make([]registrationRequest, 0, len(all))
	for _, item := range all {
		if item.Status == "New" && validRegistrationRequestID(item.ID) {
			out = append(out, item)
		}
	}
	return out
}

func registrationDisplay(item registrationRequest) string {
	username := sanitizeAdminText(item.Username, 64)
	name := sanitizeAdminText(item.Name, 64)
	switch {
	case username != "" && name != "":
		return username + " (" + name + ")"
	case username != "":
		return username
	case name != "":
		return name
	default:
		return "без имени"
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func sanitizeAdminText(value string, max int) string {
	value = strings.TrimSpace(value)
	var out strings.Builder
	count := 0
	for _, r := range value {
		if count >= max {
			break
		}
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			r = ' '
		}
		out.WriteRune(r)
		count++
	}
	return strings.TrimSpace(out.String())
}

func (b *Bot) sendAdminReply(ctx context.Context, chatID int64, text string) {
	payload := map[string]any{
		"chat_id":                  chatID,
		"text":                     text,
		"disable_web_page_preview": true,
	}
	if err := b.sendMessage(ctx, payload); err != nil {
		b.logger.Printf("telegram sendMessage failed: %v", err)
	}
}
