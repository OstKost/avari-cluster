package telegrambot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxResponseBytes   = 2 << 20
	defaultRequestTime = 15 * time.Second
)

// APIError is a sanitized Telegram Bot API error. It never contains the Bot
// Token or request URL.
type APIError struct {
	Code        int
	Description string
	RetryAfter  int
}

func (e *APIError) Error() string {
	description := strings.TrimSpace(e.Description)
	description = strings.ReplaceAll(description, "\n", " ")
	if len(description) > 200 {
		description = description[:200]
	}
	if description == "" {
		description = "request failed"
	}
	return "telegram api error " + strconv.Itoa(e.Code) + ": " + description
}

type apiEnvelope struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  *struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

type botUser struct {
	ID       int64  `json:"id"`
	IsBot    bool   `json:"is_bot"`
	Username string `json:"username"`
}

type update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *message       `json:"message"`
	CallbackQuery *callbackQuery `json:"callback_query"`
}

type callbackQuery struct {
	ID   string `json:"id"`
	From *struct {
		ID int64 `json:"id"`
	} `json:"from"`
	Message *message `json:"message"`
	Data    string   `json:"data"`
}

type message struct {
	MessageID int64  `json:"message_id"`
	Date      int64  `json:"date"`
	Text      string `json:"text"`
	Chat      struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	From *struct {
		ID int64 `json:"id"`
	} `json:"from"`
}

type inlineKeyboard struct {
	InlineKeyboard [][]inlineButton `json:"inline_keyboard"`
}

type inlineButton struct {
	Text         string      `json:"text"`
	WebApp       *webAppInfo `json:"web_app,omitempty"`
	URL          string      `json:"url,omitempty"`
	CallbackData string      `json:"callback_data,omitempty"`
}

type webAppInfo struct {
	URL string `json:"url"`
}

// Bot answers Telegram commands and configures the Mini App menu button.
type Bot struct {
	cfg    Config
	token  string
	logger *log.Logger
	client *http.Client
	now    func() time.Time
	admin  trustAdminService
	link   telegramLinkClaimer
	login  telegramLoginApprover
	mcp    mcpConfirmationService

	mcpSeenMu sync.Mutex
	mcpSeen   map[string]struct{}
}

// New validates the configuration and token and returns a bot. The logger is
// only used for sanitized operational messages; it never receives the token.
func New(cfg Config, token string, logger *log.Logger) (*Bot, error) {
	if err := cfg.normalize(); err != nil {
		return nil, err
	}
	if !tokenPattern.MatchString(token) {
		return nil, errors.New("invalid bot token format")
	}
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	var admin trustAdminService
	if cfg.Admin != nil {
		svc, err := newAdminTrust(*cfg.Admin)
		if err != nil {
			return nil, fmt.Errorf("admin trust configuration: %w", err)
		}
		admin = svc
	}
	var link telegramLinkClaimer
	var login telegramLoginApprover
	if cfg.Link != nil {
		svc, err := newAdminTrust(AdminConfig{
			NodeURL:               cfg.Link.NodeURL,
			ServerName:            cfg.Link.ServerName,
			CAFile:                cfg.Link.CAFile,
			OperatorCertFile:      cfg.Link.OperatorCertFile,
			OperatorKeyFile:       cfg.Link.OperatorKeyFile,
			RequestTimeoutSeconds: cfg.Link.RequestTimeoutSeconds,
		})
		if err != nil {
			return nil, fmt.Errorf("telegram link configuration: %w", err)
		}
		link = svc
		login = svc
	}
	var mcpService mcpConfirmationService
	if cfg.MCP != nil {
		svc, err := newAdminTrust(AdminConfig{
			NodeURL:               cfg.MCP.NodeURL,
			ServerName:            cfg.MCP.ServerName,
			CAFile:                cfg.MCP.CAFile,
			OperatorCertFile:      cfg.MCP.OperatorCertFile,
			OperatorKeyFile:       cfg.MCP.OperatorKeyFile,
			RequestTimeoutSeconds: cfg.MCP.RequestTimeoutSeconds,
		})
		if err != nil {
			return nil, fmt.Errorf("telegram mcp configuration: %w", err)
		}
		mcpService = svc
	}
	return &Bot{
		cfg:     cfg,
		token:   token,
		logger:  logger,
		client:  &http.Client{},
		now:     time.Now,
		admin:   admin,
		link:    link,
		login:   login,
		mcp:     mcpService,
		mcpSeen: map[string]struct{}{},
	}, nil
}

// Run configures the bot command list and Menu Button, then performs long
// polling until ctx is cancelled or a fatal Telegram error occurs.
func (b *Bot) Run(ctx context.Context) error {
	me, err := b.getMe(ctx)
	if err != nil {
		return fmt.Errorf("telegram getMe failed: %w", err)
	}
	if !me.IsBot || me.Username == "" {
		return errors.New("telegram getMe returned an invalid bot identity")
	}
	if err := b.setMyCommands(ctx); err != nil {
		return fmt.Errorf("telegram setMyCommands failed: %w", err)
	}
	b.setAdminCommands(ctx)
	if err := b.setMenuButton(ctx); err != nil {
		return fmt.Errorf("telegram setChatMenuButton failed: %w", err)
	}
	b.logger.Printf("avari-bot started username=@%s start_url=%s", me.Username, b.cfg.StartURL)

	if b.mcp != nil {
		pollCtx, pollCancel := context.WithCancel(ctx)
		var pollWG sync.WaitGroup
		pollWG.Add(1)
		go func() {
			defer pollWG.Done()
			b.runMCPConfirmationPolling(pollCtx)
		}()
		defer func() {
			pollCancel()
			pollWG.Wait()
		}()
	}

	var offset int64
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return nil
		}
		updates, err := b.getUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var apiErr *APIError
			if errors.As(err, &apiErr) {
				if apiErr.Code == http.StatusUnauthorized || apiErr.Code == http.StatusNotFound {
					return fmt.Errorf("telegram rejected the bot token: %w", apiErr)
				}
				if apiErr.Code == http.StatusConflict {
					b.logger.Printf("telegram getUpdates conflict (webhook or another poller is active); retrying")
				} else {
					b.logger.Printf("telegram poll failed: %v", apiErr)
				}
				if apiErr.RetryAfter > 0 {
					if !sleepContext(ctx, time.Duration(apiErr.RetryAfter)*time.Second) {
						return nil
					}
					continue
				}
			} else {
				b.logger.Printf("telegram poll failed: %v", err)
			}
			if !sleepContext(ctx, backoff) {
				return nil
			}
			if backoff < 30*time.Second {
				backoff *= 2
				if backoff > 30*time.Second {
					backoff = 30 * time.Second
				}
			}
			continue
		}
		backoff = time.Second
		for _, item := range updates {
			if item.UpdateID >= offset {
				offset = item.UpdateID + 1
			}
			b.handleUpdate(ctx, item)
		}
	}
}

func (b *Bot) handleUpdate(ctx context.Context, item update) {
	if item.CallbackQuery != nil {
		b.handleCallbackQuery(ctx, item.CallbackQuery)
		return
	}
	if item.Message == nil || item.Message.Chat.ID == 0 {
		return
	}
	if item.Message.Date > 0 && b.now().Sub(time.Unix(item.Message.Date, 0)) > b.cfg.maxUpdateAge {
		return
	}
	command, args := parseCommandArgs(item.Message.Text)
	switch command {
	case "trust", "requests", "approve", "reject":
		b.handleAdminCommand(ctx, item.Message, command, args)
		return
	case "mcp":
		b.handleMCPCommand(ctx, item.Message)
		return
	}
	if command == "start" && strings.HasPrefix(args, "link_") {
		b.handleLinkCommand(ctx, item.Message, strings.TrimPrefix(args, "link_"))
		return
	}
	if command == "start" && strings.HasPrefix(args, "login_") {
		b.handleLoginCommand(ctx, item.Message, strings.TrimPrefix(args, "login_"))
		return
	}
	switch command {
	case "start", "app", "url", "help":
	default:
		return
	}
	buttons := []inlineButton{{Text: "Открыть Mini App", WebApp: &webAppInfo{URL: b.cfg.StartURL}}}
	if b.cfg.FallbackStartURL != "" && b.cfg.FallbackStartURL != b.cfg.StartURL {
		buttons = append(buttons, inlineButton{
			Text: "Резервный URL",
			URL:  b.cfg.FallbackStartURL,
		})
	}
	if b.cfg.WebLKURL != "" {
		buttons = append(buttons, inlineButton{
			Text: "Личный кабинет",
			URL:  b.cfg.WebLKURL,
		})
	}
	keyboard := inlineKeyboard{InlineKeyboard: [][]inlineButton{buttons}}
	payload := map[string]any{
		"chat_id":                  item.Message.Chat.ID,
		"text":                     b.startMessageText(),
		"disable_web_page_preview": true,
		"reply_markup":             keyboard,
	}
	if err := b.sendMessage(ctx, payload); err != nil {
		b.logger.Printf("telegram sendMessage failed: %v", err)
		return
	}
	var userID int64
	if item.Message.From != nil {
		userID = item.Message.From.ID
	}
	b.logger.Printf("telegram command handled command=%s user_id=%d", command, userID)
}

func (b *Bot) startMessageText() string {
	var text strings.Builder
	text.WriteString("Avari Cluster · Telegram Mini App\n\n")
	text.WriteString("Основной стартовый URL: ")
	text.WriteString(b.cfg.StartURL)
	if b.cfg.FallbackStartURL != "" && b.cfg.FallbackStartURL != b.cfg.StartURL {
		text.WriteString("\nРезервный URL: ")
		text.WriteString(b.cfg.FallbackStartURL)
	}
	if b.cfg.WebLKURL != "" {
		text.WriteString("\nЛичный кабинет: ")
		text.WriteString(b.cfg.WebLKURL)
	}
	text.WriteString("\n\nОткройте Mini App кнопкой ниже. Если основной хост недоступен, используйте резервный URL.")
	return text.String()
}

func (b *Bot) mcpSettingsURL() string {
	if b.cfg.WebLKURL == "" {
		return ""
	}
	u, err := url.Parse(b.cfg.WebLKURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return b.cfg.WebLKURL
	}
	u.Fragment = "settings"
	return u.String()
}

// handleMCPCommand explains where MCP tokens are created and how confirmations
// work. The bot never creates, prints or receives long-lived MCP tokens.
func (b *Bot) handleMCPCommand(ctx context.Context, msg *message) {
	text := "Avari MCP-доступ\n\n" +
		"MCP-токены создаются в разделе «Профиль и настройки» Web ЛК (для пользователей) или Web Admin (для администраторов). " +
		"Токен показывается один раз и не отправляется ботом в чат.\n\n" +
		"Подтверждения действий MCP приходят в этот чат с inline-кнопками «Подтвердить» и «Отклонить». " +
		"Бот не создаёт и не печатает MCP-токены.\n\n" +
		"MCP-клиент подключается к /mcp/v1 API Node с заголовком Authorization: Bearer <token>."
	buttons := []inlineButton{{Text: "Открыть Mini App", URL: b.cfg.StartURL}}
	if settingsURL := b.mcpSettingsURL(); settingsURL != "" {
		buttons = []inlineButton{{Text: "Open MCP settings", URL: settingsURL}}
	}
	payload := map[string]any{
		"chat_id":                  msg.Chat.ID,
		"text":                     text,
		"disable_web_page_preview": true,
		"reply_markup":             inlineKeyboard{InlineKeyboard: [][]inlineButton{buttons}},
	}
	if err := b.sendMessage(ctx, payload); err != nil {
		b.logger.Printf("telegram mcp reply failed: %v", err)
		return
	}
	var userID int64
	if msg.From != nil {
		userID = msg.From.ID
	}
	b.logger.Printf("telegram command handled command=mcp user_id=%d", userID)
}

func (b *Bot) handleLinkCommand(ctx context.Context, msg *message, rawToken string) {
	if msg.Chat.Type != "private" || msg.From == nil || msg.From.ID <= 0 {
		return
	}
	send := func(text string) {
		if err := b.sendMessage(ctx, map[string]any{
			"chat_id":                  msg.Chat.ID,
			"text":                     text,
			"disable_web_page_preview": true,
		}); err != nil {
			b.logger.Printf("telegram link reply failed: %v", err)
		}
	}
	if b.link == nil {
		send("Привязка Telegram через бота не настроена на этом сервере. Откройте Web ЛК и привяжите аккаунт в разделе «Профиль».")
		return
	}
	token := rawToken
	if fields := strings.Fields(rawToken); len(fields) > 0 {
		token = fields[0]
	}
	if !linkTokenPattern.MatchString(token) {
		send("Ссылка привязки некорректна. Получите новую ссылку в Web ЛК.")
		return
	}
	result, err := b.link.ClaimTelegramLink(ctx, token, msg.From.ID)
	if err != nil {
		b.logger.Printf("telegram link claim failed user_id=%d", msg.From.ID)
		send("Не удалось привязать Telegram.\n\n" + publicAdminErrorMessage(err))
		return
	}
	label := result.Name
	if label == "" {
		label = result.Login
	}
	role := "пользователь"
	if result.Role == "admin" {
		role = "администратор"
	}
	keyboard := inlineKeyboard{InlineKeyboard: [][]inlineButton{{
		{Text: "Открыть Mini App", WebApp: &webAppInfo{URL: b.cfg.StartURL}},
	}}}
	if err := b.sendMessage(ctx, map[string]any{
		"chat_id":                  msg.Chat.ID,
		"text":                     "Telegram привязан к аккаунту " + label + " (" + role + "). Откройте Mini App кнопкой ниже.",
		"disable_web_page_preview": true,
		"reply_markup":             keyboard,
	}); err != nil {
		b.logger.Printf("telegram link success reply failed: %v", err)
		return
	}
	b.logger.Printf("telegram link handled user_id=%d actor_id=%s", msg.From.ID, result.ActorID)
}

func parseCommand(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return ""
	}
	command := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	if index := strings.IndexByte(command, '@'); index >= 0 {
		command = command[:index]
	}
	return command
}

func parseCommandArgs(text string) (string, string) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "/") {
		return "", ""
	}
	token := trimmed
	args := ""
	if index := strings.IndexAny(trimmed, " \t\r\n"); index >= 0 {
		token = trimmed[:index]
		args = strings.TrimSpace(trimmed[index:])
	}
	return parseCommand(token), args
}

func (b *Bot) getMe(ctx context.Context) (botUser, error) {
	var out botUser
	if err := b.call(ctx, "getMe", map[string]any{}, &out, defaultRequestTime); err != nil {
		return botUser{}, err
	}
	return out, nil
}

func (b *Bot) setMyCommands(ctx context.Context) error {
	payload := map[string]any{
		"commands": []map[string]string{
			{"command": "start", "description": "Открыть Avari Cluster"},
			{"command": "url", "description": "Стартовый URL Mini App"},
			{"command": "mcp", "description": "MCP-токены и настройка"},
		},
	}
	return b.call(ctx, "setMyCommands", payload, nil, defaultRequestTime)
}

func (b *Bot) setAdminCommands(ctx context.Context) {
	if b.cfg.Admin == nil {
		return
	}
	commands := []map[string]string{
		{"command": "start", "description": "Открыть Avari Cluster"},
		{"command": "url", "description": "Стартовый URL Mini App"},
		{"command": "help", "description": "Справка"},
		{"command": "mcp", "description": "MCP-токены и настройка"},
		{"command": "trust", "description": "Статус trust checkpoint"},
		{"command": "requests", "description": "Заявки на регистрацию"},
		{"command": "approve", "description": "Одобрить заявку по ID"},
		{"command": "reject", "description": "Отклонить заявку с причиной"},
	}
	for _, userID := range b.cfg.Admin.AllowedUserIDs {
		payload := map[string]any{
			"scope":    map[string]any{"type": "chat", "chat_id": userID},
			"commands": commands,
		}
		if err := b.call(ctx, "setMyCommands", payload, nil, defaultRequestTime); err != nil {
			b.logger.Printf("telegram setMyCommands admin scope failed: %v", err)
		}
	}
}

func (b *Bot) setMenuButton(ctx context.Context) error {
	payload := map[string]any{
		"menu_button": map[string]any{
			"type":    "web_app",
			"text":    b.cfg.MenuButtonText,
			"web_app": map[string]string{"url": b.cfg.StartURL},
		},
	}
	return b.call(ctx, "setChatMenuButton", payload, nil, defaultRequestTime)
}

func (b *Bot) getUpdates(ctx context.Context, offset int64) ([]update, error) {
	payload := map[string]any{
		"timeout":         b.cfg.PollTimeoutSeconds,
		"allowed_updates": []string{"message", "callback_query"},
	}
	if offset > 0 {
		payload["offset"] = offset
	}
	var out []update
	if err := b.call(ctx, "getUpdates", payload, &out, b.cfg.pollTimeout+defaultRequestTime); err != nil {
		return nil, err
	}
	return out, nil
}

func (b *Bot) sendMessage(ctx context.Context, payload map[string]any) error {
	return b.call(ctx, "sendMessage", payload, nil, defaultRequestTime)
}

func (b *Bot) call(ctx context.Context, method string, payload any, out any, timeout time.Duration) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return errors.New("encode request")
	}
	return b.callHTTP(ctx, method, "application/json", body, out, timeout)
}

type botMultipartFile struct {
	Field       string
	Filename    string
	ContentType string
	Data        []byte
}

// callMultipart uploads one file part with additional text fields to a
// Telegram Bot API method. Request bytes and files are never logged.
func (b *Bot) callMultipart(ctx context.Context, method string, fields map[string]string, file botMultipartFile, timeout time.Duration) error {
	if file.Field == "" || file.Filename == "" || file.ContentType == "" || len(file.Data) == 0 || len(file.Data) > maxPrivateFileBytes {
		return errors.New("invalid upload")
	}
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := writer.WriteField(key, fields[key]); err != nil {
			return errors.New("encode request")
		}
	}
	header := make(textproto.MIMEHeader)
	safeFilename := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(file.Filename)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, file.Field, safeFilename))
	header.Set("Content-Type", file.ContentType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return errors.New("encode request")
	}
	if _, err := part.Write(file.Data); err != nil {
		return errors.New("encode request")
	}
	if err := writer.Close(); err != nil {
		return errors.New("encode request")
	}
	if buf.Len() > maxResponseBytes {
		return errors.New("request too large")
	}
	return b.callHTTP(ctx, method, writer.FormDataContentType(), buf.Bytes(), nil, timeout)
}

func (b *Bot) callHTTP(ctx context.Context, method, contentType string, body []byte, out any, timeout time.Duration) error {
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, b.cfg.APIBase+"/bot"+b.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("build request")
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Accept", "application/json")
	response, err := b.client.Do(request)
	if err != nil {
		if requestCtx.Err() != nil && ctx.Err() == nil {
			return errors.New("request timeout")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("network request failed")
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return errors.New("read response failed")
	}
	var envelope apiEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return errors.New("invalid telegram response")
	}
	if !envelope.OK {
		apiErr := &APIError{Code: envelope.ErrorCode, Description: envelope.Description}
		if apiErr.Code == 0 {
			apiErr.Code = response.StatusCode
		}
		if envelope.Parameters != nil {
			apiErr.RetryAfter = envelope.Parameters.RetryAfter
		}
		return apiErr
	}
	if out == nil || len(envelope.Result) == 0 || string(envelope.Result) == "null" {
		return nil
	}
	if err := json.Unmarshal(envelope.Result, out); err != nil {
		return errors.New("invalid telegram result")
	}
	return nil
}

func sleepContext(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
