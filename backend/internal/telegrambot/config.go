// Package telegrambot implements the minimal Avari Cluster Telegram bot:
// it configures the trusted start URL/menu button and answers /start with
// the TMA bootstrap URL. It only talks to Telegram over outbound HTTPS long
// polling; the Bot Token is read from a private 0600 file and never logged.
package telegrambot

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultAPIBase            = "https://api.telegram.org"
	defaultMenuButtonText     = "Открыть Avari Keys"
	defaultPollTimeoutSeconds = 25
	defaultMaxUpdateAge       = 10 * time.Minute
	maxConfigBytes            = 64 << 10
	maxTokenBytes             = 4096

	defaultTrustRequestTimeoutSeconds = 15
)

var tokenPattern = regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{20,}$`)

// Config is the JSON configuration for avari-bot. It never contains the Bot
// Token itself; TokenFile points to a separate 0600 file.
type Config struct {
	TokenFile           string       `json:"token_file"`
	StartURL            string       `json:"start_url"`
	FallbackStartURL    string       `json:"fallback_start_url,omitempty"`
	WebLKURL            string       `json:"web_lk_url,omitempty"`
	MenuButtonText      string       `json:"menu_button_text,omitempty"`
	APIBase             string       `json:"api_base,omitempty"`
	PollTimeoutSeconds  int          `json:"poll_timeout_seconds,omitempty"`
	MaxUpdateAgeSeconds int          `json:"max_update_age_seconds,omitempty"`
	Admin               *AdminConfig `json:"admin,omitempty"`
	Link                *LinkConfig  `json:"link,omitempty"`
	MCP                 *MCPConfig   `json:"mcp,omitempty"`

	pollTimeout  time.Duration
	maxUpdateAge time.Duration
}

// AdminConfig enables administrator-only trust status and registration
// request commands in the bot. It points to operator mTLS material only; no
// authority key or issuer journal is stored by the bot. Deprecated fields are
// accepted for compatibility with existing configs and ignored.
type AdminConfig struct {
	AllowedUserIDs        []int64 `json:"allowed_user_ids"`
	NodeURL               string  `json:"node_url"`
	ServerName            string  `json:"server_name,omitempty"`
	Cluster               string  `json:"cluster"`
	NodeID                string  `json:"node_id"`
	CAFile                string  `json:"ca_file"`
	OperatorCertFile      string  `json:"operator_cert_file"`
	OperatorKeyFile       string  `json:"operator_key_file"`
	AuthorityKeyFile      string  `json:"authority_key_file,omitempty"`
	IssuerDBFile          string  `json:"issuer_db_file,omitempty"`
	CheckpointTTLSeconds  int     `json:"checkpoint_ttl_seconds,omitempty"`
	RequestTimeoutSeconds int     `json:"request_timeout_seconds,omitempty"`
}

// LinkConfig enables Telegram deep-link account binding in the bot. It uses
// operator mTLS to claim one-time tokens on the Node; the Bot Token itself is
// never sent to Node.
type LinkConfig struct {
	NodeURL               string `json:"node_url"`
	ServerName            string `json:"server_name,omitempty"`
	CAFile                string `json:"ca_file"`
	OperatorCertFile      string `json:"operator_cert_file"`
	OperatorKeyFile       string `json:"operator_key_file"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds,omitempty"`
}

// MCPConfig enables polling of pending MCP write confirmations from Node over
// operator mTLS and inline confirmation buttons in Telegram. The bot never
// receives MCP tokens.
type MCPConfig struct {
	NodeURL               string `json:"node_url"`
	ServerName            string `json:"server_name,omitempty"`
	CAFile                string `json:"ca_file"`
	OperatorCertFile      string `json:"operator_cert_file"`
	OperatorKeyFile       string `json:"operator_key_file"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds,omitempty"`
	PollIntervalSeconds   int    `json:"poll_interval_seconds,omitempty"`

	pollInterval time.Duration
}

// LoadConfig reads and validates one JSON configuration object.
func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read bot config: %w", err)
	}
	if len(raw) == 0 || len(raw) > maxConfigBytes {
		return Config{}, errors.New("bot config is empty or too large")
	}
	var cfg Config
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse bot config: %w", err)
	}
	if dec.Decode(new(any)) == nil {
		return Config{}, errors.New("bot config must contain a single JSON object")
	}
	if err := cfg.normalize(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) normalize() error {
	if c.TokenFile == "" || !filepath.IsAbs(c.TokenFile) {
		return errors.New("token_file must be an absolute path")
	}
	if err := validateHTTPSURL("start_url", c.StartURL); err != nil {
		return err
	}
	if c.FallbackStartURL != "" {
		if err := validateHTTPSURL("fallback_start_url", c.FallbackStartURL); err != nil {
			return err
		}
	}
	if c.WebLKURL != "" {
		if err := validateHTTPSURL("web_lk_url", c.WebLKURL); err != nil {
			return err
		}
	}
	if c.MenuButtonText == "" {
		c.MenuButtonText = defaultMenuButtonText
	}
	if n := utf8.RuneCountInString(c.MenuButtonText); n == 0 || n > 64 {
		return errors.New("menu_button_text must contain 1..64 characters")
	}
	if c.APIBase == "" {
		c.APIBase = defaultAPIBase
	}
	u, err := url.Parse(c.APIBase)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname()))) {
		return errors.New("api_base must be an https URL or an http loopback URL")
	}
	c.APIBase = strings.TrimRight(c.APIBase, "/")
	if c.PollTimeoutSeconds == 0 {
		c.PollTimeoutSeconds = defaultPollTimeoutSeconds
	}
	if c.PollTimeoutSeconds < 1 || c.PollTimeoutSeconds > 60 {
		return errors.New("poll_timeout_seconds must be between 1 and 60")
	}
	c.pollTimeout = time.Duration(c.PollTimeoutSeconds) * time.Second
	if c.MaxUpdateAgeSeconds == 0 {
		c.maxUpdateAge = defaultMaxUpdateAge
	} else if c.MaxUpdateAgeSeconds < 1 || c.MaxUpdateAgeSeconds > 86400 {
		return errors.New("max_update_age_seconds must be between 1 and 86400")
	} else {
		c.maxUpdateAge = time.Duration(c.MaxUpdateAgeSeconds) * time.Second
	}
	if c.Admin != nil {
		if err := c.Admin.normalize(); err != nil {
			return err
		}
	}
	if c.Link != nil {
		if err := c.Link.normalize(); err != nil {
			return err
		}
	}
	if c.MCP != nil {
		if err := c.MCP.normalize(); err != nil {
			return err
		}
	}
	return nil
}

func (c *MCPConfig) normalize() error {
	u, err := url.Parse(c.NodeURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("mcp.node_url must be an absolute https URL without path, query or fragment")
	}
	c.NodeURL = strings.TrimRight(c.NodeURL, "/")
	if c.ServerName != "" && (len(c.ServerName) > 253 || strings.ContainsAny(c.ServerName, " \t\r\n/\\@")) {
		return errors.New("mcp.server_name is invalid")
	}
	paths := []struct {
		name  string
		value string
	}{
		{"ca_file", c.CAFile},
		{"operator_cert_file", c.OperatorCertFile},
		{"operator_key_file", c.OperatorKeyFile},
	}
	for _, item := range paths {
		if item.value == "" || !filepath.IsAbs(item.value) {
			return fmt.Errorf("mcp.%s must be an absolute path", item.name)
		}
	}
	if c.RequestTimeoutSeconds == 0 {
		c.RequestTimeoutSeconds = defaultTrustRequestTimeoutSeconds
	}
	if c.RequestTimeoutSeconds < 1 || c.RequestTimeoutSeconds > 60 {
		return errors.New("mcp.request_timeout_seconds must be between 1 and 60")
	}
	if c.PollIntervalSeconds == 0 {
		c.PollIntervalSeconds = 2
	}
	if c.PollIntervalSeconds < 1 || c.PollIntervalSeconds > 60 {
		return errors.New("mcp.poll_interval_seconds must be between 1 and 60")
	}
	c.pollInterval = time.Duration(c.PollIntervalSeconds) * time.Second
	return nil
}

func (c *LinkConfig) normalize() error {
	u, err := url.Parse(c.NodeURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("link.node_url must be an absolute https URL without path, query or fragment")
	}
	c.NodeURL = strings.TrimRight(c.NodeURL, "/")
	if c.ServerName != "" && (len(c.ServerName) > 253 || strings.ContainsAny(c.ServerName, " \t\r\n/\\@")) {
		return errors.New("link.server_name is invalid")
	}
	paths := []struct {
		name  string
		value string
	}{
		{"ca_file", c.CAFile},
		{"operator_cert_file", c.OperatorCertFile},
		{"operator_key_file", c.OperatorKeyFile},
	}
	for _, item := range paths {
		if item.value == "" || !filepath.IsAbs(item.value) {
			return fmt.Errorf("link.%s must be an absolute path", item.name)
		}
	}
	if c.RequestTimeoutSeconds == 0 {
		c.RequestTimeoutSeconds = defaultTrustRequestTimeoutSeconds
	}
	if c.RequestTimeoutSeconds < 1 || c.RequestTimeoutSeconds > 60 {
		return errors.New("link.request_timeout_seconds must be between 1 and 60")
	}
	return nil
}

func (c *AdminConfig) normalize() error {
	if len(c.AllowedUserIDs) == 0 || len(c.AllowedUserIDs) > 100 {
		return errors.New("admin.allowed_user_ids must contain 1..100 Telegram user IDs")
	}
	seen := make(map[int64]struct{}, len(c.AllowedUserIDs))
	for _, id := range c.AllowedUserIDs {
		if id <= 0 {
			return errors.New("admin.allowed_user_ids entries must be positive integers")
		}
		if _, exists := seen[id]; exists {
			return errors.New("admin.allowed_user_ids must not contain duplicates")
		}
		seen[id] = struct{}{}
	}
	u, err := url.Parse(c.NodeURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("admin.node_url must be an absolute https URL without path, query or fragment")
	}
	c.NodeURL = strings.TrimRight(c.NodeURL, "/")
	if c.ServerName != "" && (len(c.ServerName) > 253 || strings.ContainsAny(c.ServerName, " \t\r\n/\\@")) {
		return errors.New("admin.server_name is invalid")
	}
	if err := validateAdminID("cluster", c.Cluster); err != nil {
		return err
	}
	if err := validateAdminID("node_id", c.NodeID); err != nil {
		return err
	}
	paths := []struct {
		name  string
		value string
	}{
		{"ca_file", c.CAFile},
		{"operator_cert_file", c.OperatorCertFile},
		{"operator_key_file", c.OperatorKeyFile},
	}
	for _, item := range paths {
		if item.value == "" || !filepath.IsAbs(item.value) {
			return fmt.Errorf("admin.%s must be an absolute path", item.name)
		}
	}
	if c.RequestTimeoutSeconds == 0 {
		c.RequestTimeoutSeconds = defaultTrustRequestTimeoutSeconds
	}
	if c.RequestTimeoutSeconds < 1 || c.RequestTimeoutSeconds > 60 {
		return errors.New("admin.request_timeout_seconds must be between 1 and 60")
	}
	return nil
}

func validateAdminID(name, value string) error {
	if value == "" || len(value) > 128 {
		return fmt.Errorf("admin.%s must contain 1..128 characters", name)
	}
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-') {
			return fmt.Errorf("admin.%s contains invalid characters", name)
		}
	}
	return nil
}

func (c *AdminConfig) allowsUser(userID int64) bool {
	if c == nil {
		return false
	}
	for _, allowed := range c.AllowedUserIDs {
		if allowed == userID {
			return true
		}
	}
	return false
}

func validateHTTPSURL(name, value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("%s must be an absolute https URL", name)
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// LoadToken reads the Bot Token from a regular file that is inaccessible to
// group and other users. The returned error never includes the token value.
func LoadToken(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("read bot token file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("bot token must be a regular file")
	}
	if info.Mode().Perm()&0077 != 0 {
		return "", errors.New("bot token file must not be accessible to group or other users")
	}
	if info.Size() <= 0 || info.Size() > maxTokenBytes {
		return "", errors.New("invalid bot token file size")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read bot token file: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if !tokenPattern.MatchString(token) {
		return "", errors.New("invalid bot token format")
	}
	return token, nil
}
