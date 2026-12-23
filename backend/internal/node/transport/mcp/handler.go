package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	protocolVersion     = "2025-03-26"
	serverName          = "avari-node"
	serverVersion       = "1"
	defaultMaxBody      = 256 << 10
	defaultRateLimit    = 60
	rateLimitWindowSecs = 60
	rateLimitRetryAfter = "60"
	rateLimitMaxEntries = 4096
)

var supportedProtocolVersions = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Options wires the handler dependencies. Main composes real implementations;
// tests may use fakes.
type Options struct {
	Authenticate func(ctx context.Context, rawToken string) (Principal, error)
	Backend      Backend
	Audit        func(ctx context.Context, actorID, action, outcome, detail string) error
	Now          func() time.Time
	MaxBody      int64
	// RateLimitPerMinute bounds requests per bearer token per one-minute
	// fixed window. Zero or negative uses the default (60).
	RateLimitPerMinute int
}

type rateWindow struct {
	window int64
	count  int
}

// Handler serves POST /mcp/v1 with Streamable HTTP JSON-RPC 2.0 responses.
type Handler struct {
	authenticate func(ctx context.Context, rawToken string) (Principal, error)
	backend      Backend
	audit        func(ctx context.Context, actorID, action, outcome, detail string) error
	maxBody      int64
	now          func() time.Time
	tools        []toolDef
	rateLimit    int
	rateMu       sync.Mutex
	rateWindows  map[string]rateWindow
}

// NewHandler validates dependencies and builds the MCP handler.
func NewHandler(opts Options) (*Handler, error) {
	if opts.Authenticate == nil || opts.Backend == nil {
		return nil, errors.New("mcp handler requires authenticate and backend")
	}
	maxBody := opts.MaxBody
	if maxBody <= 0 {
		maxBody = defaultMaxBody
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	rateLimit := opts.RateLimitPerMinute
	if rateLimit <= 0 {
		rateLimit = defaultRateLimit
	}
	return &Handler{
		authenticate: opts.Authenticate,
		backend:      opts.Backend,
		audit:        opts.Audit,
		maxBody:      maxBody,
		now:          now,
		tools:        newToolDefs(),
		rateLimit:    rateLimit,
		rateWindows:  map[string]rateWindow{},
	}, nil
}

func (h *Handler) allowRate(key string) bool {
	h.rateMu.Lock()
	defer h.rateMu.Unlock()
	window := h.now().Unix() / rateLimitWindowSecs
	if len(h.rateWindows) > rateLimitMaxEntries {
		for k, entry := range h.rateWindows {
			if entry.window != window {
				delete(h.rateWindows, k)
			}
		}
	}
	entry := h.rateWindows[key]
	if entry.window != window {
		entry = rateWindow{window: window}
	}
	if entry.count >= h.rateLimit {
		h.rateWindows[key] = entry
		return false
	}
	entry.count++
	h.rateWindows[key] = entry
	return true
}

func (h *Handler) recordAudit(ctx context.Context, actorID, action, outcome, detail string) {
	if h.audit == nil {
		return
	}
	if len(detail) > 512 {
		detail = detail[:512]
	}
	_ = h.audit(ctx, actorID, action, outcome, detail)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeHTTPError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func rpcID(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage("null")
	}
	return trimmed
}

func writeRPCResult(w http.ResponseWriter, id json.RawMessage, result any) {
	writeJSON(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: rpcID(id), Result: result})
}

func writeRPCError(w http.ResponseWriter, status int, id json.RawMessage, code int, message string) {
	writeJSON(w, status, rpcResponse{JSONRPC: "2.0", ID: rpcID(id), Error: &rpcError{Code: code, Message: message}})
}

func bearerToken(r *http.Request) (string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}
	scheme, value, ok := strings.Cut(strings.TrimSpace(values[0]), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 512 || strings.ContainsAny(value, " \t\r\n") {
		return "", false
	}
	return value, true
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func decodeRPCRequest(body []byte) (rpcRequest, int, bool) {
	var req rpcRequest
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return rpcRequest{}, -32700, false
		}
		return rpcRequest{}, -32600, false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return rpcRequest{}, -32700, false
	}
	return req, 0, true
}

func validRPCID(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return true
	}
	var value any
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return false
	}
	switch value.(type) {
	case nil, string, float64:
		return true
	default:
		return false
	}
}

func toolResult(value any) map[string]any {
	raw, err := json.Marshal(value)
	if err != nil {
		return toolErrorResult("unavailable", "tool unavailable")
	}
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": string(raw)}},
		"structuredContent": json.RawMessage(raw),
		"isError":           false,
	}
}

func toolErrorResult(code, message string) map[string]any {
	payload := map[string]any{"error": map[string]string{"code": code, "message": message}}
	raw, _ := json.Marshal(payload)
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": string(raw)}},
		"structuredContent": json.RawMessage(raw),
		"isError":           true,
	}
}

func auditDetail(toolName, target, reason string) string {
	detail := "tool=" + toolName
	if target != "" {
		detail += " " + target
	}
	if reason != "" {
		detail += " reason=" + reason
	}
	return detail
}

// ServeHTTP implements one Streamable HTTP JSON-RPC POST request. Sessions and
// CSRF cookies are never accepted here; the bearer token is the only authority.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeHTTPError(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	token, ok := bearerToken(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeHTTPError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	principal, err := h.authenticate(r.Context(), token)
	if err != nil || principal.ActorID == "" || !principal.TelegramBound ||
		(principal.Role != "user" && principal.Role != "admin") {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeHTTPError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if principal.Scopes == nil {
		principal.Scopes = []string{}
	}
	rateKey := principal.TokenID
	if rateKey == "" {
		rateKey = principal.ActorID
	}
	if !h.allowRate(rateKey) {
		w.Header().Set("Retry-After", rateLimitRetryAfter)
		h.recordAudit(r.Context(), principal.ActorID, "mcp_tool_call", "Denied", "reason=rate_limited")
		writeHTTPError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeRPCError(w, http.StatusUnsupportedMediaType, nil, -32600, "JSON required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, h.maxBody)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeRPCError(w, http.StatusRequestEntityTooLarge, nil, -32600, "request too large")
			return
		}
		writeRPCError(w, http.StatusBadRequest, nil, -32700, "parse error")
		return
	}
	req, parseCode, ok := decodeRPCRequest(body)
	if !ok {
		if parseCode == -32700 {
			writeRPCError(w, http.StatusBadRequest, nil, -32700, "parse error")
		} else {
			writeRPCError(w, http.StatusBadRequest, nil, -32600, "invalid request")
		}
		return
	}
	hasID := len(bytes.TrimSpace(req.ID)) > 0
	if !validRPCID(req.ID) {
		writeRPCError(w, http.StatusBadRequest, nil, -32600, "invalid request")
		return
	}
	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		writeRPCError(w, http.StatusBadRequest, req.ID, -32600, "invalid request")
		return
	}
	if !hasID {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusAccepted)
		return
	}
	id := req.ID
	switch req.Method {
	case "initialize":
		h.initialize(w, id, req.Params)
	case "ping":
		writeRPCResult(w, id, map[string]any{})
	case "tools/list":
		h.listTools(w, id, req.Params, principal)
	case "tools/call":
		h.callTool(w, r, id, req.Params, principal)
	default:
		writeRPCError(w, http.StatusOK, id, -32601, "method not found")
	}
}

func (h *Handler) initialize(w http.ResponseWriter, id json.RawMessage, params json.RawMessage) {
	version := protocolVersion
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		var input struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if err := json.Unmarshal(trimmed, &input); err != nil {
			writeRPCError(w, http.StatusOK, id, -32602, "invalid params")
			return
		}
		if supportedProtocolVersions[input.ProtocolVersion] {
			version = input.ProtocolVersion
		}
	}
	writeRPCResult(w, id, map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]any{"name": serverName, "version": serverVersion},
	})
}

type wireTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func (h *Handler) listTools(w http.ResponseWriter, id json.RawMessage, params json.RawMessage, p Principal) {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		var input struct {
			Cursor string `json:"cursor"`
		}
		if err := json.Unmarshal(trimmed, &input); err != nil {
			writeRPCError(w, http.StatusOK, id, -32602, "invalid params")
			return
		}
		if input.Cursor != "" {
			writeRPCError(w, http.StatusOK, id, -32602, "invalid cursor")
			return
		}
	}
	tools := make([]wireTool, 0, len(h.tools))
	for _, def := range h.tools {
		if !toolAllowed(def, p) {
			continue
		}
		tools = append(tools, wireTool{Name: def.Name, Description: def.Description, InputSchema: def.InputSchema})
	}
	writeRPCResult(w, id, map[string]any{"tools": tools})
}

func (h *Handler) callTool(w http.ResponseWriter, r *http.Request, id json.RawMessage, params json.RawMessage, p Principal) {
	var input struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
		Meta      json.RawMessage `json:"_meta"`
	}
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		writeRPCError(w, http.StatusOK, id, -32602, "invalid params")
		return
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&input); err != nil {
		writeRPCError(w, http.StatusOK, id, -32602, "invalid params")
		return
	}
	if err := dec.Decode(new(any)); err != io.EOF || input.Name == "" {
		writeRPCError(w, http.StatusOK, id, -32602, "invalid params")
		return
	}
	def, ok := findTool(h.tools, input.Name)
	if !ok {
		h.recordAudit(r.Context(), p.ActorID, "mcp_tool_call", "Denied", "unknown_tool")
		writeRPCResult(w, id, toolErrorResult("unknown_tool", "unknown tool"))
		return
	}
	if !toolAllowed(def, p) {
		h.recordAudit(r.Context(), p.ActorID, "mcp_tool_call", "Denied", auditDetail(def.Name, "", "forbidden"))
		writeRPCResult(w, id, toolErrorResult("forbidden", "tool not permitted"))
		return
	}
	args, target, err := def.parse(input.Arguments)
	if err != nil {
		h.recordAudit(r.Context(), p.ActorID, "mcp_tool_call", "Denied", auditDetail(def.Name, "", "invalid_arguments"))
		writeRPCResult(w, id, toolErrorResult("invalid_request", "invalid arguments"))
		return
	}
	value, err := def.call(r.Context(), h.backend, p, args)
	if err != nil {
		code := "unavailable"
		message := "tool unavailable"
		outcome := "Error"
		switch {
		case errors.Is(err, ErrNotFound):
			code, message, outcome = "not_found", "not found", "Error"
		case errors.Is(err, ErrForbidden):
			code, message, outcome = "forbidden", "forbidden", "Denied"
		case errors.Is(err, ErrConflict):
			code, message, outcome = "conflict", "conflict", "Error"
		case errors.Is(err, ErrInvalid):
			code, message, outcome = "invalid_request", "invalid request", "Denied"
		}
		h.recordAudit(r.Context(), p.ActorID, "mcp_tool_call", outcome, auditDetail(def.Name, target, code))
		writeRPCResult(w, id, toolErrorResult(code, message))
		return
	}
	h.recordAudit(r.Context(), p.ActorID, "mcp_tool_call", "Allowed", auditDetail(def.Name, target, ""))
	writeRPCResult(w, id, toolResult(value))
}
