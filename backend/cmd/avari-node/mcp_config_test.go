package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mcptransport "github.com/OstKost/avari-cluster/backend/internal/node/transport/mcp"
)

func TestMCPConfigDefaultsValidationAndUnknownFields(t *testing.T) {
	var cfg config
	dec := json.NewDecoder(strings.NewReader(`{"MCP":{"enabled":true,"token_ttl_days":30}}`))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.MCP == nil || !cfg.MCP.Enabled || cfg.MCP.TokenTTLDays != 30 {
		t.Fatalf("decoded MCP: %+v", cfg.MCP)
	}
	ttl, err := mcpTokenTTL(cfg)
	if err != nil || ttl != 30*24*time.Hour {
		t.Fatalf("ttl=%v err=%v", ttl, err)
	}
	// Disabled by default (missing block) and zero days uses the 90 day default.
	if ttl, err := mcpTokenTTL(config{}); err != nil || ttl != 90*24*time.Hour {
		t.Fatalf("default ttl=%v err=%v", ttl, err)
	}
	if ttl, err := mcpTokenTTL(config{MCP: &mcpConfig{}}); err != nil || ttl != 90*24*time.Hour {
		t.Fatalf("zero days ttl=%v err=%v", ttl, err)
	}
	if _, err := mcpTokenTTL(config{MCP: &mcpConfig{TokenTTLDays: 1}}); err != nil {
		t.Fatalf("min days: %v", err)
	}
	if _, err := mcpTokenTTL(config{MCP: &mcpConfig{TokenTTLDays: 365}}); err != nil {
		t.Fatalf("max days: %v", err)
	}
	for _, days := range []int{-1, 366} {
		if _, err := mcpTokenTTL(config{MCP: &mcpConfig{TokenTTLDays: days}}); err == nil {
			t.Fatalf("days=%d accepted", days)
		}
	}
	// Unknown fields remain rejected, including inside the MCP block.
	for _, body := range []string{
		`{"MCP":{"enabled":true,"unknown":1}}`,
		`{"MCP":{"enabled":true,"token_ttl_days":10},"Unknown":true}`,
	} {
		var c config
		dec := json.NewDecoder(strings.NewReader(body))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err == nil {
			t.Fatalf("unknown field accepted: %s", body)
		}
	}
	// Default configuration has MCP disabled.
	if cfg := (config{}); cfg.MCP != nil {
		t.Fatal("MCP must default to nil/disabled")
	}
}

type stubMCPBackend struct{ mcptransport.Backend }

func TestMCPDisabledRouteReturns404AndEnabledMountsHandler(t *testing.T) {
	if !publicPath("/mcp/v1") {
		t.Fatal("/mcp/v1 must bypass the session/operator wrapper")
	}
	// Disabled (nil or explicit false) -> 404 JSON, never bearer-auth.
	for _, cfg := range []*mcpConfig{nil, {Enabled: false}} {
		mux := http.NewServeMux()
		if err := registerMCP(mux, cfg, mcptransport.Options{}); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/mcp/v1", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer synthetic-token")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") != "no-store" ||
			!strings.Contains(w.Body.String(), `"code":"not_found"`) {
			t.Fatalf("disabled route: %d %s", w.Code, w.Body.String())
		}
	}
	// Enabled with minimal dependencies is mounted; a missing bearer returns
	// 401 from the handler, not 404 from the disabled fallback.
	mux := http.NewServeMux()
	err := registerMCP(mux, &mcpConfig{Enabled: true}, mcptransport.Options{
		Authenticate: func(context.Context, string) (mcptransport.Principal, error) {
			return mcptransport.Principal{}, errors.New("no token")
		},
		Backend: &stubMCPBackend{},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp/v1", io.NopCloser(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("enabled route without bearer: %d %s", w.Code, w.Body.String())
	}
	// Enabled without required dependencies is a configuration error.
	if err := registerMCP(http.NewServeMux(), &mcpConfig{Enabled: true}, mcptransport.Options{}); err == nil {
		t.Fatal("enabled MCP without dependencies accepted")
	}
}
