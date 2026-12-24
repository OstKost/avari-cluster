package telegrambot

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testToken = "123456789:" + "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghij"

type recordedCall struct {
	Method string
	Body   map[string]any
}

type fakeTelegram struct {
	t           *testing.T
	token       string
	mu          sync.Mutex
	calls       []recordedCall
	updatesPoll int
	updates     [][]map[string]any
	sent        chan struct{}
	sendOnce    sync.Once
}

func (f *fakeTelegram) handler(w http.ResponseWriter, r *http.Request) {
	prefix := "/bot" + f.token + "/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		f.t.Errorf("unexpected API path prefix")
		http.NotFound(w, r)
		return
	}
	method := strings.TrimPrefix(r.URL.Path, prefix)
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		f.t.Errorf("decode %s body: %v", method, err)
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.calls = append(f.calls, recordedCall{Method: method, Body: body})
	f.mu.Unlock()
	writeOK := func(result any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}
	switch method {
	case "getMe":
		writeOK(map[string]any{"id": 123456789, "is_bot": true, "username": "avari_test_bot"})
	case "setMyCommands", "setChatMenuButton":
		writeOK(true)
	case "getUpdates":
		f.mu.Lock()
		index := f.updatesPoll
		f.updatesPoll++
		var batch []map[string]any
		if index < len(f.updates) {
			batch = f.updates[index]
		}
		f.mu.Unlock()
		if index >= len(f.updates) {
			<-r.Context().Done()
			return
		}
		writeOK(batch)
	case "sendMessage":
		writeOK(map[string]any{"message_id": 1})
		f.sendOnce.Do(func() { close(f.sent) })
	case "editMessageText":
		writeOK(map[string]any{"message_id": 1})
	case "answerCallbackQuery":
		writeOK(true)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeTelegram) snapshot() []recordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedCall, len(f.calls))
	copy(out, f.calls)
	return out
}

func startFakeTelegram(t *testing.T, token string, updates ...[]map[string]any) (*fakeTelegram, *httptest.Server) {
	t.Helper()
	fake := &fakeTelegram{t: t, token: token, updates: updates, sent: make(chan struct{})}
	server := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(server.Close)
	return fake, server
}

func testConfig(apiBase string) Config {
	return Config{
		TokenFile:           "/etc/avari-bot/bot-token",
		StartURL:            "https://bree.avari.dev/tma/",
		FallbackStartURL:    "https://keys.avari.dev/tma/",
		MenuButtonText:      "Открыть Avari Keys",
		APIBase:             apiBase,
		PollTimeoutSeconds:  1,
		MaxUpdateAgeSeconds: 600,
	}
}

func TestLoadTokenRequiresPrivateRegularFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token")
	if err := os.WriteFile(path, []byte(testToken), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadToken(path); err == nil {
		t.Fatal("world-readable token accepted")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	token, err := LoadToken(path)
	if err != nil || token != testToken {
		t.Fatalf("LoadToken = %q, %v", token, err)
	}
	if err := os.WriteFile(path, []byte("not-a-token"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadToken(path); err == nil || strings.Contains(err.Error(), "not-a-token") {
		t.Fatalf("invalid token error = %v", err)
	}
}

func TestLoadConfigDefaultsAndValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	valid := map[string]any{
		"token_file":         filepath.Join(dir, "token"),
		"start_url":          "https://bree.avari.dev/tma/",
		"fallback_start_url": "https://keys.avari.dev/tma/",
	}
	raw, _ := json.Marshal(valid)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIBase != defaultAPIBase || cfg.MenuButtonText != defaultMenuButtonText || cfg.PollTimeoutSeconds != defaultPollTimeoutSeconds || cfg.maxUpdateAge != defaultMaxUpdateAge {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	invalid := map[string]any{"token_file": "relative", "start_url": "http://bree.avari.dev/tma/"}
	raw, _ = json.Marshal(invalid)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("invalid config accepted")
	}
}

func TestRunConfiguresMenuAndRepliesToStart(t *testing.T) {
	fake, server := startFakeTelegram(t, testToken, []map[string]any{{
		"update_id": 100,
		"message": map[string]any{
			"message_id": 1,
			"date":       time.Now().Unix(),
			"text":       "/start@avari_test_bot payload",
			"chat":       map[string]any{"id": 42, "type": "private"},
			"from":       map[string]any{"id": 4242},
		},
	}})
	var logs bytes.Buffer
	logger := log.New(&logs, "", 0)
	bot, err := New(testConfig(server.URL), testToken, logger)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- bot.Run(ctx) }()
	select {
	case <-fake.sent:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("sendMessage not called")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		calls := fake.snapshot()
		if len(calls) > 0 && calls[len(calls)-1].Method == "getUpdates" && len(calls) >= 6 {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	calls := fake.snapshot()
	var menu, message, secondPoll map[string]any
	var pollCount int
	for _, call := range calls {
		switch call.Method {
		case "setChatMenuButton":
			menu = call.Body
		case "sendMessage":
			message = call.Body
		case "getUpdates":
			pollCount++
			if pollCount == 2 {
				secondPoll = call.Body
			}
		}
	}
	if menu == nil {
		t.Fatal("setChatMenuButton was not called")
	}
	button := menu["menu_button"].(map[string]any)
	if button["type"] != "web_app" || button["text"] != "Открыть Avari Keys" {
		t.Fatalf("unexpected menu button: %#v", button)
	}
	if button["web_app"].(map[string]any)["url"] != "https://bree.avari.dev/tma/" {
		t.Fatalf("unexpected menu web_app: %#v", button["web_app"])
	}
	if message == nil {
		t.Fatal("sendMessage was not called")
	}
	if message["chat_id"].(float64) != 42 {
		t.Fatalf("chat_id = %#v", message["chat_id"])
	}
	text := message["text"].(string)
	if !strings.Contains(text, "https://bree.avari.dev/tma/") || !strings.Contains(text, "https://keys.avari.dev/tma/") {
		t.Fatalf("start message missing URLs: %q", text)
	}
	keyboard := message["reply_markup"].(map[string]any)["inline_keyboard"].([]any)[0].([]any)
	if len(keyboard) != 2 {
		t.Fatalf("inline keyboard rows = %#v", keyboard)
	}
	webAppButton := keyboard[0].(map[string]any)
	if webAppButton["web_app"].(map[string]any)["url"] != "https://bree.avari.dev/tma/" {
		t.Fatalf("inline web_app button = %#v", webAppButton)
	}
	if keyboard[1].(map[string]any)["url"] != "https://keys.avari.dev/tma/" {
		t.Fatalf("fallback inline button = %#v", keyboard[1])
	}
	if secondPoll == nil || secondPoll["offset"].(float64) != 101 {
		t.Fatalf("second getUpdates offset = %#v", secondPoll)
	}
	if strings.Contains(logs.String(), testToken) {
		t.Fatal("token leaked to logs")
	}
	if !strings.Contains(logs.String(), "user_id=4242") {
		t.Fatalf("expected handled user id in log: %s", logs.String())
	}
}

func TestStaleAndNonCommandUpdatesAreIgnored(t *testing.T) {
	fake, server := startFakeTelegram(t, testToken, []map[string]any{{}})
	bot, err := New(testConfig(server.URL), testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	bot.now = func() time.Time { return time.Unix(10000, 0) }
	bot.handleUpdate(context.Background(), update{UpdateID: 1, Message: &message{
		Text: "/start", Date: 10000 - 3600, Chat: struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		}{ID: 7},
	}})
	bot.handleUpdate(context.Background(), update{UpdateID: 2, Message: &message{
		Text: "hello", Date: 10000, Chat: struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		}{ID: 7},
	}})
	if calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("unexpected API calls: %#v", calls)
	}
}

func TestUnauthorizedDoesNotLeakToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"})
	}))
	defer server.Close()
	var logs bytes.Buffer
	bot, err := New(testConfig(server.URL), testToken, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	err = bot.Run(context.Background())
	if err == nil {
		t.Fatal("expected fatal error")
	}
	if strings.Contains(err.Error(), testToken) || strings.Contains(logs.String(), testToken) {
		t.Fatal("token leaked in error or logs")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("error = %v", err)
	}
}

func TestParseCommand(t *testing.T) {
	cases := map[string]string{
		"/start":              "start",
		"/start payload":      "start",
		"/start@AvariKeysBot": "start",
		"/URL@other":          "url",
		"  /help  ":           "help",
		"hello":               "",
		"":                    "",
	}
	for input, want := range cases {
		if got := parseCommand(input); got != want {
			t.Errorf("parseCommand(%q) = %q, want %q", input, got, want)
		}
	}
}

type fakeLinkClaimer struct {
	token string
	user  int64
	res   telegramLinkResult
	err   error
}

func (f *fakeLinkClaimer) ClaimTelegramLink(_ context.Context, token string, userID int64) (telegramLinkResult, error) {
	f.token = token
	f.user = userID
	return f.res, f.err
}

func TestStartDeepLinkLinksTelegramAccount(t *testing.T) {
	fake, server := startFakeTelegram(t, testToken)
	bot, err := New(testConfig(server.URL), testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	claimer := &fakeLinkClaimer{res: telegramLinkResult{ActorID: "user-1", Login: "user@avari", Name: "Алексей", Role: "user"}}
	bot.link = claimer
	bot.now = func() time.Time { return time.Unix(10000, 0) }
	token := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	bot.handleUpdate(context.Background(), update{UpdateID: 1, Message: &message{
		Text: "/start link_" + token, Date: 10000,
		Chat: struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		}{ID: 42, Type: "private"},
		From: &struct {
			ID int64 `json:"id"`
		}{ID: 4242},
	}})
	if claimer.token != token || claimer.user != 4242 {
		t.Fatalf("claim = %q %d", claimer.token, claimer.user)
	}
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].Method != "sendMessage" {
		t.Fatalf("calls = %#v", calls)
	}
	text := calls[0].Body["text"].(string)
	if !strings.Contains(text, "Алексей") || !strings.Contains(text, "пользователь") {
		t.Fatalf("unexpected success text: %q", text)
	}
	if _, ok := calls[0].Body["reply_markup"]; !ok {
		t.Fatal("success reply missing Mini App button")
	}
}

func TestStartDeepLinkErrorsAreSafe(t *testing.T) {
	fake, server := startFakeTelegram(t, testToken)
	bot, err := New(testConfig(server.URL), testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	bot.link = &fakeLinkClaimer{err: newAdminError(nil, "Ссылка привязки недействительна или уже использована. Получите новую ссылку в Web ЛК.")}
	bot.now = func() time.Time { return time.Unix(10000, 0) }
	token := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	bot.handleUpdate(context.Background(), update{UpdateID: 1, Message: &message{
		Text: "/start link_" + token, Date: 10000,
		Chat: struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		}{ID: 42, Type: "private"},
		From: &struct {
			ID int64 `json:"id"`
		}{ID: 4242},
	}})
	calls := fake.snapshot()
	if len(calls) != 1 {
		t.Fatalf("calls = %#v", calls)
	}
	text := calls[0].Body["text"].(string)
	if !strings.Contains(text, "Не удалось привязать Telegram") || strings.Contains(text, token) {
		t.Fatalf("unexpected error text: %q", text)
	}
}

type fakeLoginApprover struct {
	token string
	user  int64
	res   telegramLoginResult
	err   error
}

func (f *fakeLoginApprover) ClaimTelegramLogin(_ context.Context, token string, userID int64) (telegramLoginResult, error) {
	f.token = token
	f.user = userID
	return f.res, f.err
}

func TestStartDeepLinkConfirmsBrowserLoginAfterButton(t *testing.T) {
	fake, server := startFakeTelegram(t, testToken)
	bot, err := New(testConfig(server.URL), testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	approver := &fakeLoginApprover{res: telegramLoginResult{ActorID: "user-1", Login: "user@avari", Name: "Алексей", Role: "user"}}
	bot.login = approver
	bot.now = func() time.Time { return time.Unix(10000, 0) }
	token := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	chat := struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	}{ID: 42, Type: "private"}
	from := &struct {
		ID int64 `json:"id"`
	}{ID: 4242}
	bot.handleUpdate(context.Background(), update{UpdateID: 1, Message: &message{
		Text: "/start login_" + token, Date: 10000, Chat: chat, From: from,
	}})
	if approver.token != "" {
		t.Fatal("login must not be approved on /start without explicit confirmation")
	}
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].Method != "sendMessage" {
		t.Fatalf("prompt calls = %#v", calls)
	}
	prompt := calls[0].Body["text"].(string)
	if !strings.Contains(prompt, "Подтвердите вход") || strings.Contains(prompt, token) {
		t.Fatalf("unexpected prompt text: %q", prompt)
	}
	keyboard := calls[0].Body["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	row := keyboard[0].([]any)
	confirm := row[0].(map[string]any)
	cancel := row[1].(map[string]any)
	if confirm["callback_data"] != "login:ok:"+token || cancel["callback_data"] != "login:no" {
		t.Fatalf("callback buttons = %#v", row)
	}

	bot.handleUpdate(context.Background(), update{UpdateID: 2, CallbackQuery: &callbackQuery{
		ID: "cbq-login-1", From: from, Data: "login:ok:" + token,
		Message: &message{MessageID: 7, Chat: chat},
	}})
	if approver.token != token || approver.user != 4242 {
		t.Fatalf("claim = %q %d", approver.token, approver.user)
	}
	calls = fake.snapshot()
	if len(calls) != 3 || calls[1].Method != "answerCallbackQuery" || calls[2].Method != "editMessageText" {
		t.Fatalf("confirmation calls = %#v", calls)
	}
	text := calls[2].Body["text"].(string)
	if !strings.Contains(text, "Вход в Avari Cluster подтверждён") || !strings.Contains(text, "Алексей") || !strings.Contains(text, "пользователь") || strings.Contains(text, token) {
		t.Fatalf("unexpected login confirmation text: %q", text)
	}
}

func TestStartDeepLinkLoginErrorsAreSafe(t *testing.T) {
	fake, server := startFakeTelegram(t, testToken)
	bot, err := New(testConfig(server.URL), testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	bot.login = &fakeLoginApprover{err: newAdminError(nil, "Ссылка входа недействительна или уже использована. Начните вход снова.")}
	bot.now = func() time.Time { return time.Unix(10000, 0) }
	token := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	chat := struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	}{ID: 42, Type: "private"}
	from := &struct {
		ID int64 `json:"id"`
	}{ID: 4242}
	bot.handleUpdate(context.Background(), update{UpdateID: 1, Message: &message{
		Text: "/start login_" + token, Date: 10000, Chat: chat, From: from,
	}})
	bot.handleUpdate(context.Background(), update{UpdateID: 2, CallbackQuery: &callbackQuery{
		ID: "cbq-login-2", From: from, Data: "login:ok:" + token,
		Message: &message{MessageID: 7, Chat: chat},
	}})
	calls := fake.snapshot()
	if len(calls) != 3 {
		t.Fatalf("calls = %#v", calls)
	}
	text := calls[2].Body["text"].(string)
	if !strings.Contains(text, "Не удалось подтвердить вход") || strings.Contains(text, token) {
		t.Fatalf("unexpected login error text: %q", text)
	}
}

func TestMCPCommandExplainsWebSettingsAndUsesSafeURLJoin(t *testing.T) {
	fake, server := startFakeTelegram(t, testToken)
	cfg := testConfig(server.URL)
	cfg.WebLKURL = "https://lk.example.test/app?tab=profile"
	bot, err := New(cfg, testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	bot.now = func() time.Time { return time.Unix(10000, 0) }
	bot.handleUpdate(context.Background(), update{UpdateID: 1, Message: &message{
		Text: "/mcp", Date: 10000,
		Chat: struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		}{ID: 42, Type: "private"},
		From: &struct {
			ID int64 `json:"id"`
		}{ID: 4242},
	}})
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].Method != "sendMessage" {
		t.Fatalf("calls = %#v", calls)
	}
	text, _ := calls[0].Body["text"].(string)
	for _, want := range []string{"Web ЛК", "Web Admin", "/mcp/v1", "inline", "не печатает"} {
		if !strings.Contains(text, want) {
			t.Fatalf("mcp text missing %q: %q", want, text)
		}
	}
	if strings.Contains(text, testToken) {
		t.Fatal("bot token leaked to /mcp message")
	}
	keyboard := calls[0].Body["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	row := keyboard[0].([]any)
	button := row[0].(map[string]any)
	if button["text"] != "Open MCP settings" {
		t.Fatalf("button text = %#v", button["text"])
	}
	if button["url"] != "https://lk.example.test/app?tab=profile#settings" {
		t.Fatalf("mcp settings url = %#v", button["url"])
	}
}

func TestMCPCommandFallsBackToStartURLAndWorksInGroup(t *testing.T) {
	fake, server := startFakeTelegram(t, testToken)
	bot, err := New(testConfig(server.URL), testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	bot.now = func() time.Time { return time.Unix(10000, 0) }
	bot.handleUpdate(context.Background(), update{UpdateID: 1, Message: &message{
		Text: "/mcp@avari_test_bot", Date: 10000,
		Chat: struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		}{ID: -500, Type: "group"},
		From: &struct {
			ID int64 `json:"id"`
		}{ID: 4242},
	}})
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].Method != "sendMessage" {
		t.Fatalf("calls = %#v", calls)
	}
	keyboard := calls[0].Body["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	button := keyboard[0].([]any)[0].(map[string]any)
	if button["text"] != "Открыть Mini App" || button["url"] != bot.cfg.StartURL {
		t.Fatalf("fallback button = %#v", button)
	}
	if _, hasWebApp := button["web_app"]; hasWebApp {
		t.Fatalf("group-safe mcp button must not use web_app: %#v", button)
	}
}

func TestSetMyCommandsIncludesMCP(t *testing.T) {
	fake, server := startFakeTelegram(t, testToken)
	bot, err := New(testConfig(server.URL), testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := bot.setMyCommands(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].Method != "setMyCommands" {
		t.Fatalf("calls = %#v", calls)
	}
	raw, _ := json.Marshal(calls[0].Body["commands"])
	for _, command := range []string{"start", "url", "mcp"} {
		if !strings.Contains(string(raw), `"`+command+`"`) {
			t.Fatalf("command list missing %s: %s", command, raw)
		}
	}
}
