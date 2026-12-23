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
)

var tokenPattern = regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{20,}$`)

// Config is the JSON configuration for avari-bot. It never contains the Bot
// Token itself; TokenFile points to a separate 0600 file.
type Config struct {
	TokenFile           string `json:"token_file"`
	StartURL            string `json:"start_url"`
	FallbackStartURL    string `json:"fallback_start_url,omitempty"`
	MenuButtonText      string `json:"menu_button_text,omitempty"`
	APIBase             string `json:"api_base,omitempty"`
	PollTimeoutSeconds  int    `json:"poll_timeout_seconds,omitempty"`
	MaxUpdateAgeSeconds int    `json:"max_update_age_seconds,omitempty"`

	pollTimeout  time.Duration
	maxUpdateAge time.Duration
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
	return nil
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
