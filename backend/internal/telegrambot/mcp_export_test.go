package telegrambot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type multipartCall struct {
	Method      string
	Fields      map[string]string
	PartName    string
	Filename    string
	ContentType string
	Data        []byte
}

type multipartTelegram struct {
	t           *testing.T
	rejectPhoto bool
	mu          sync.Mutex
	jsonCalls   []recordedCall
	files       []multipartCall
}

func (m *multipartTelegram) handler(w http.ResponseWriter, r *http.Request) {
	prefix := "/bot" + testToken + "/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	method := strings.TrimPrefix(r.URL.Path, prefix)
	writeOK := func(result any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}
	switch method {
	case "sendDocument", "sendPhoto":
		if method == "sendPhoto" && m.rejectPhoto {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 400, "description": "synthetic photo rejection"})
			return
		}
		reader, err := r.MultipartReader()
		if err != nil {
			m.t.Errorf("multipart reader %s: %v", method, err)
			http.Error(w, "bad multipart", http.StatusBadRequest)
			return
		}
		call := multipartCall{Method: method, Fields: map[string]string{}}
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				m.t.Errorf("next part %s: %v", method, err)
				http.Error(w, "bad part", http.StatusBadRequest)
				return
			}
			data, err := io.ReadAll(io.LimitReader(part, maxPrivateFileBytes+1))
			if err != nil {
				m.t.Errorf("read part %s: %v", method, err)
				http.Error(w, "bad part", http.StatusBadRequest)
				return
			}
			if part.FileName() != "" {
				call.PartName = part.FormName()
				call.Filename = part.FileName()
				call.ContentType = part.Header.Get("Content-Type")
				call.Data = data
			} else {
				call.Fields[part.FormName()] = string(data)
			}
			part.Close()
		}
		m.mu.Lock()
		m.files = append(m.files, call)
		m.mu.Unlock()
		writeOK(map[string]any{"message_id": 1})
	case "sendMessage", "editMessageText", "answerCallbackQuery", "getMe", "setMyCommands", "setChatMenuButton":
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			m.t.Errorf("decode %s: %v", method, err)
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.jsonCalls = append(m.jsonCalls, recordedCall{Method: method, Body: body})
		m.mu.Unlock()
		if method == "answerCallbackQuery" {
			writeOK(true)
		} else {
			writeOK(map[string]any{"message_id": 1})
		}
	default:
		http.NotFound(w, r)
	}
}

func newMultipartTelegram(t *testing.T, rejectPhoto bool) (*multipartTelegram, *httptest.Server) {
	t.Helper()
	tg := &multipartTelegram{t: t, rejectPhoto: rejectPhoto}
	server := httptest.NewServer(http.HandlerFunc(tg.handler))
	t.Cleanup(server.Close)
	return tg, server
}

func (m *multipartTelegram) snapshot() ([]recordedCall, []multipartCall) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]recordedCall(nil), m.jsonCalls...), append([]multipartCall(nil), m.files...)
}

func (m *multipartTelegram) jsonCall(method string) []recordedCall {
	calls, _ := m.snapshot()
	var out []recordedCall
	for _, call := range calls {
		if call.Method == method {
			out = append(out, call)
		}
	}
	return out
}

func testExportPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for x := 0; x < 16; x++ {
		for y := 0; y < 16; y++ {
			if (x+y)%2 == 0 {
				img.Set(x, y, color.RGBA{A: 255})
			} else {
				img.Set(x, y, color.RGBA{R: 255, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func exportArtifact(config, qr []byte, qrAvailable bool) *mcpExportArtifact {
	sum := sha256.Sum256(config)
	art := &mcpExportArtifact{
		Filename:     "avari-p-exp-1.conf",
		ConfigBase64: base64.StdEncoding.EncodeToString(config),
		QRAvailable:  qrAvailable,
		Size:         len(config),
		SHA256:       hex.EncodeToString(sum[:]),
		ExpiresAt:    "2026-12-24T12:05:00Z",
	}
	if qrAvailable {
		art.QRPNGBase64 = base64.StdEncoding.EncodeToString(qr)
	}
	return art
}

func TestMCPCallbackExportSendsDocumentAndQRPhoto(t *testing.T) {
	tg, server := newMultipartTelegram(t, false)
	var logs bytes.Buffer
	bot, err := New(testConfig(server.URL), testToken, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	config := []byte("secret-config-MARKER\n" + "vless" + "://synthetic@127.0.0.1:443\n")
	qr := testExportPNG(t)
	art := exportArtifact(config, qr, true)
	service := &fakeMCPConfirmationService{decision: mcpDecisionResult{
		ActionID: "mcpact-Exp1", OperationID: "mcp-op-exp", Status: "applied", Artifact: art,
	}}
	bot.mcp = service
	bot.handleUpdate(context.Background(), callbackUpdate(1, 4242, 4242, "private", "mcp:mcpact-Exp1:a"))

	_, _, decisions := service.calls()
	if len(decisions) != 1 || decisions[0].Decision != "approve" || decisions[0].TelegramID != 4242 {
		t.Fatalf("decisions: %+v", decisions)
	}
	jsonCalls, files := tg.snapshot()
	if len(files) != 2 {
		t.Fatalf("multipart files=%d calls=%+v", len(files), files)
	}
	doc, photo := files[0], files[1]
	if doc.Method != "sendDocument" || doc.PartName != "document" || doc.Filename != "avari-p-exp-1.conf" ||
		doc.ContentType != "application/octet-stream" || !bytes.Equal(doc.Data, config) ||
		doc.Fields["chat_id"] != "4242" || !strings.Contains(doc.Fields["caption"], "Конфигурация профиля p-exp-1") {
		t.Fatalf("document upload: %+v", doc)
	}
	if photo.Method != "sendPhoto" || photo.PartName != "photo" || photo.Filename != "avari-p-exp-1-qr.png" ||
		photo.ContentType != "image/png" || !bytes.Equal(photo.Data, qr) ||
		photo.Fields["chat_id"] != "4242" || photo.Fields["caption"] != "QR-код конфигурации" {
		t.Fatalf("photo upload: %+v", photo)
	}
	// No raw contents or links in callback answers/edited replies.
	for _, call := range jsonCalls {
		raw, _ := json.Marshal(call.Body)
		for _, secret := range []string{
			testToken, "secret-config-MARKER", "vless://", art.ConfigBase64, art.QRPNGBase64,
		} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("message call %s leaked %q: %s", call.Method, secret, raw)
			}
		}
	}
	edits := tg.jsonCall("editMessageText")
	if len(edits) != 1 || !strings.Contains(edits[0].Body["text"].(string), "файл конфигурации и QR") ||
		!strings.Contains(edits[0].Body["text"].(string), "mcp-op-exp") {
		t.Fatalf("edited reply: %+v", edits)
	}
	for _, secret := range []string{testToken, "secret-config-MARKER", "vless://", art.ConfigBase64, art.QRPNGBase64} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("logs leaked %q: %s", secret, logs.String())
		}
	}
}

func TestMCPCallbackExportQRUnavailableSendsOnlyDocumentAndNote(t *testing.T) {
	tg, server := newMultipartTelegram(t, false)
	var logs bytes.Buffer
	bot, err := New(testConfig(server.URL), testToken, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	config := []byte("secret-config-SMALL-MARKER")
	art := exportArtifact(config, nil, false)
	service := &fakeMCPConfirmationService{decision: mcpDecisionResult{
		ActionID: "mcpact-Exp2", OperationID: "mcp-op-exp2", Status: "applied", Artifact: art,
	}}
	bot.mcp = service
	bot.handleUpdate(context.Background(), callbackUpdate(2, 4242, 4242, "private", "mcp:mcpact-Exp2:a"))

	_, files := tg.snapshot()
	if len(files) != 1 || files[0].Method != "sendDocument" || !bytes.Equal(files[0].Data, config) {
		t.Fatalf("files with unavailable QR: %+v", files)
	}
	notes := tg.jsonCall("sendMessage")
	if len(notes) != 1 || !strings.Contains(notes[0].Body["text"].(string), "QR недоступен") ||
		strings.Contains(notes[0].Body["text"].(string), "secret-config") {
		t.Fatalf("QR unavailable note: %+v", notes)
	}
	edits := tg.jsonCall("editMessageText")
	if len(edits) != 1 || strings.Contains(edits[0].Body["text"].(string), "и QR") ||
		!strings.Contains(edits[0].Body["text"].(string), "файл конфигурации отправлен") {
		t.Fatalf("QR unavailable reply: %+v", edits)
	}
	jsonCalls, _ := tg.snapshot()
	raw, _ := json.Marshal(jsonCalls)
	for _, secret := range []string{testToken, "secret-config-SMALL-MARKER", art.ConfigBase64} {
		if strings.Contains(string(raw), secret) || strings.Contains(logs.String(), secret) {
			t.Fatalf("QR unavailable path leaked %q", secret)
		}
	}
}

func TestMCPCallbackExportPhotoFailureFallsBackToDocument(t *testing.T) {
	tg, server := newMultipartTelegram(t, true)
	var logs bytes.Buffer
	bot, err := New(testConfig(server.URL), testToken, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	config := []byte("secret-config-fallback")
	qr := testExportPNG(t)
	art := exportArtifact(config, qr, true)
	service := &fakeMCPConfirmationService{decision: mcpDecisionResult{
		ActionID: "mcpact-Exp3", OperationID: "mcp-op-exp3", Status: "applied", Artifact: art,
	}}
	bot.mcp = service
	bot.handleUpdate(context.Background(), callbackUpdate(3, 4242, 4242, "private", "mcp:mcpact-Exp3:a"))

	_, files := tg.snapshot()
	if len(files) != 2 {
		t.Fatalf("fallback files=%d %+v", len(files), files)
	}
	if files[0].Method != "sendDocument" || !bytes.Equal(files[0].Data, config) || files[0].Filename != "avari-p-exp-1.conf" {
		t.Fatalf("config document: %+v", files[0])
	}
	if files[1].Method != "sendDocument" || files[1].Filename != "avari-p-exp-1-qr.png" ||
		files[1].ContentType != "image/png" || files[1].PartName != "document" || !bytes.Equal(files[1].Data, qr) {
		t.Fatalf("QR document fallback: %+v", files[1])
	}
	notes := tg.jsonCall("sendMessage")
	if len(notes) != 1 || !strings.Contains(notes[0].Body["text"].(string), "QR отправлен документом") {
		t.Fatalf("fallback note: %+v", notes)
	}
	for _, secret := range []string{testToken, "secret-config-fallback", art.ConfigBase64, art.QRPNGBase64, "synthetic photo rejection"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("fallback logs leaked %q: %s", secret, logs.String())
		}
	}
}

func TestMCPCallbackExportInvalidArtifactNeverSendsFiles(t *testing.T) {
	tg, server := newMultipartTelegram(t, false)
	var logs bytes.Buffer
	bot, err := New(testConfig(server.URL), testToken, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	bad := &mcpExportArtifact{
		Filename: "avari-p-exp-1.conf", ConfigBase64: "not-valid-base64!!!",
		QRAvailable: false, Size: 3,
	}
	service := &fakeMCPConfirmationService{decision: mcpDecisionResult{
		ActionID: "mcpact-Exp4", OperationID: "mcp-op-exp4", Status: "applied", Artifact: bad,
	}}
	bot.mcp = service
	bot.handleUpdate(context.Background(), callbackUpdate(4, 4242, 4242, "private", "mcp:mcpact-Exp4:a"))
	_, files := tg.snapshot()
	if len(files) != 0 {
		t.Fatalf("invalid artifact sent files: %+v", files)
	}
	edits := tg.jsonCall("editMessageText")
	if len(edits) != 1 || !strings.Contains(edits[0].Body["text"].(string), "некорректный артефакт") ||
		strings.Contains(edits[0].Body["text"].(string), "not-valid-base64") {
		t.Fatalf("invalid artifact reply: %+v", edits)
	}
	if strings.Contains(logs.String(), "not-valid-base64") || strings.Contains(logs.String(), testToken) {
		t.Fatalf("invalid artifact logs: %s", logs.String())
	}
}

func TestDecodeMCPExportArtifactValidation(t *testing.T) {
	config := []byte("synthetic-config-validation")
	qr := testExportPNG(t)
	valid := exportArtifact(config, qr, true)
	if decoded, err := decodeMCPExportArtifact(valid); err != nil || !bytes.Equal(decoded.Config, config) || !bytes.Equal(decoded.QRPNG, qr) {
		t.Fatalf("valid artifact: %+v %v", decoded, err)
	}
	badCases := map[string]func(*mcpExportArtifact){
		"bad filename":      func(a *mcpExportArtifact) { a.Filename = "../avari-p.conf" },
		"missing suffix":    func(a *mcpExportArtifact) { a.Filename = "avari-p-exp-1.txt" },
		"size mismatch":     func(a *mcpExportArtifact) { a.Size++ },
		"sha mismatch":      func(a *mcpExportArtifact) { a.SHA256 = strings.Repeat("0", 64) },
		"bad sha":           func(a *mcpExportArtifact) { a.SHA256 = "not-hex" },
		"whitespace base64": func(a *mcpExportArtifact) { a.ConfigBase64 = "c3ludGhl\ndGlj" },
		"invalid png":       func(a *mcpExportArtifact) { a.QRPNGBase64 = base64.StdEncoding.EncodeToString([]byte("not-png")) },
		"missing qr bytes":  func(a *mcpExportArtifact) { a.QRPNGBase64 = "" },
		"unexpected qr":     func(a *mcpExportArtifact) { a.QRAvailable = false },
		"oversized config": func(a *mcpExportArtifact) {
			big := bytes.Repeat([]byte("A"), maxMCPExportConfigBytes+1)
			a.ConfigBase64 = base64.StdEncoding.EncodeToString(big)
			a.Size = len(big)
			a.SHA256 = ""
		},
		"oversized base64": func(a *mcpExportArtifact) {
			a.ConfigBase64 = strings.Repeat("A", maxMCPArtifactBase64Bytes+1)
		},
	}
	for name, mutate := range badCases {
		copy := *valid
		mutate(&copy)
		if decoded, err := decodeMCPExportArtifact(&copy); err == nil {
			t.Fatalf("%s accepted: %+v", name, decoded)
		}
	}
	// Absent sha256 is optional when everything else is valid.
	noHash := *valid
	noHash.SHA256 = ""
	noHash.ConfigBase64 = base64.StdEncoding.EncodeToString(config)
	if _, err := decodeMCPExportArtifact(&noHash); err != nil {
		t.Fatalf("optional sha256 rejected: %v", err)
	}
}
