package updater

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	defaultStateFile   = "/var/lib/avari-cluster-updater/state.json"
	defaultStagingDir  = "/var/cache/avari-cluster-updater"
	defaultHTTPTimeout = 5 * time.Minute
	defaultCmdTimeout  = 10 * time.Minute
	defaultMaxArtifact = int64(1 << 30)
)

type Config struct {
	ManifestURL         string     `json:"manifest_url"`
	SignatureURL        string     `json:"signature_url,omitempty"`
	PublicKeyFile       string     `json:"public_key_file"`
	AuthTokenFile       string     `json:"auth_token_file,omitempty"`
	Channel             string     `json:"channel,omitempty"`
	StateFile           string     `json:"state_file,omitempty"`
	StagingDir          string     `json:"staging_dir,omitempty"`
	LockFile            string     `json:"lock_file,omitempty"`
	Root                string     `json:"root,omitempty"`
	Prefix              string     `json:"prefix,omitempty"`
	CompatFile          string     `json:"compat_file"`
	UpgradeScript       string     `json:"upgrade_script"`
	PreApplyCommands    [][]string `json:"pre_apply_commands,omitempty"`
	PostApplyCommands   [][]string `json:"post_apply_commands,omitempty"`
	HealthcheckCommands [][]string `json:"healthcheck_commands,omitempty"`
	AllowInsecureHTTP   bool       `json:"allow_insecure_http,omitempty"`
	HTTPTimeout         string     `json:"http_timeout,omitempty"`
	CommandTimeout      string     `json:"command_timeout,omitempty"`
	MaxArtifactBytes    int64      `json:"max_artifact_bytes,omitempty"`
	OS                  string     `json:"os,omitempty"`
	Arch                string     `json:"arch,omitempty"`
	httpTimeout         time.Duration
	commandTimeout      time.Duration
}

func LoadConfig(path string) (*Config, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("config must be a regular file")
	}
	if info.Mode().Perm()&0022 != 0 {
		return nil, errors.New("config must not be writable by group or others")
	}
	if info.Size() <= 0 || info.Size() > 1<<20 {
		return nil, errors.New("config size is out of range")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.Normalize(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) Normalize() error {
	if c.Root == "" {
		c.Root = "/"
	}
	if c.Prefix == "" {
		c.Prefix = "/usr/local/libexec/avari"
	}
	if c.Channel == "" {
		c.Channel = "stable"
	}
	if c.StateFile == "" {
		c.StateFile = defaultStateFile
	}
	if c.StagingDir == "" {
		c.StagingDir = defaultStagingDir
	}
	if c.LockFile == "" {
		c.LockFile = c.StateFile + ".lock"
	}
	if c.HTTPTimeout == "" {
		c.HTTPTimeout = defaultHTTPTimeout.String()
	}
	if c.CommandTimeout == "" {
		c.CommandTimeout = defaultCmdTimeout.String()
	}
	if c.MaxArtifactBytes == 0 {
		c.MaxArtifactBytes = defaultMaxArtifact
	}
	if c.OS == "" {
		c.OS = runtime.GOOS
	}
	if c.Arch == "" {
		c.Arch = runtime.GOARCH
	}
	if c.SignatureURL == "" && c.ManifestURL != "" {
		c.SignatureURL = c.ManifestURL + ".sig"
	}

	for name, value := range map[string]string{
		"manifest_url":    c.ManifestURL,
		"signature_url":   c.SignatureURL,
		"public_key_file": c.PublicKeyFile,
		"compat_file":     c.CompatFile,
		"upgrade_script":  c.UpgradeScript,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	for _, u := range []struct {
		name string
		raw  string
	}{
		{"manifest_url", c.ManifestURL},
		{"signature_url", c.SignatureURL},
	} {
		parsed, err := url.Parse(u.raw)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil {
			return fmt.Errorf("invalid %s", u.name)
		}
		if parsed.Scheme != "https" && !(c.AllowInsecureHTTP && parsed.Scheme == "http") {
			return fmt.Errorf("%s must use https", u.name)
		}
	}
	if strings.TrimSpace(c.Channel) == "" {
		return errors.New("channel must not be empty")
	}
	for name, value := range map[string]string{
		"public_key_file": c.PublicKeyFile,
		"state_file":      c.StateFile,
		"staging_dir":     c.StagingDir,
		"lock_file":       c.LockFile,
		"root":            c.Root,
		"prefix":          c.Prefix,
		"compat_file":     c.CompatFile,
		"upgrade_script":  c.UpgradeScript,
	} {
		if !filepath.IsAbs(value) {
			return fmt.Errorf("%s must be an absolute path", name)
		}
	}
	if c.AuthTokenFile != "" && !filepath.IsAbs(c.AuthTokenFile) {
		return errors.New("auth_token_file must be an absolute path")
	}
	ht, err := time.ParseDuration(c.HTTPTimeout)
	if err != nil || ht <= 0 {
		return errors.New("http_timeout must be a positive duration")
	}
	ct, err := time.ParseDuration(c.CommandTimeout)
	if err != nil || ct <= 0 {
		return errors.New("command_timeout must be a positive duration")
	}
	if c.MaxArtifactBytes <= 0 || c.MaxArtifactBytes > int64(4<<30) {
		return errors.New("max_artifact_bytes is out of range")
	}
	if c.OS == "" || c.Arch == "" {
		return errors.New("os and arch must not be empty")
	}
	for name, cmds := range map[string][][]string{
		"pre_apply_commands":   c.PreApplyCommands,
		"post_apply_commands":  c.PostApplyCommands,
		"healthcheck_commands": c.HealthcheckCommands,
	} {
		for i, cmd := range cmds {
			if len(cmd) == 0 || strings.TrimSpace(cmd[0]) == "" {
				return fmt.Errorf("%s[%d] must not be empty", name, i)
			}
		}
	}
	c.httpTimeout = ht
	c.commandTimeout = ct
	return nil
}

func (c *Config) HTTPTimeoutDuration() time.Duration    { return c.httpTimeout }
func (c *Config) CommandTimeoutDuration() time.Duration { return c.commandTimeout }
