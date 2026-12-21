package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Result struct {
	Status    string `json:"status"`
	Current   string `json:"current"`
	Available string `json:"available,omitempty"`
	Applied   bool   `json:"applied,omitempty"`
}

type Engine struct {
	Config    *Config
	PublicKey ed25519.PublicKey
	Compat    *Compat
	Client    *http.Client
	Stdout    io.Writer
	Stderr    io.Writer
	Now       func() time.Time
	authToken string
}

func readTokenFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("auth token must be a private regular file (0600)")
	}
	if info.Size() <= 0 || info.Size() > 4096 {
		return "", errors.New("auth token file size is out of range")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(b))
	if token == "" {
		return "", errors.New("auth token file is empty")
	}
	return token, nil
}

func NewEngine(cfg *Config) (*Engine, error) {
	pub, err := ReadPublicKeyFile(cfg.PublicKeyFile)
	if err != nil {
		return nil, fmt.Errorf("load public key: %w", err)
	}
	compat, err := LoadCompat(cfg.CompatFile)
	if err != nil {
		return nil, fmt.Errorf("load compatibility matrix: %w", err)
	}
	token := ""
	if cfg.AuthTokenFile != "" {
		token, err = readTokenFile(cfg.AuthTokenFile)
		if err != nil {
			return nil, fmt.Errorf("load auth token: %w", err)
		}
	}
	client := &http.Client{
		Timeout: cfg.HTTPTimeoutDuration(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return checkURL(req.URL, cfg.AllowInsecureHTTP)
		},
	}
	return &Engine{
		Config:    cfg,
		PublicKey: pub,
		Compat:    compat,
		Client:    client,
		Stdout:    io.Discard,
		Stderr:    io.Discard,
		Now:       time.Now,
		authToken: token,
	}, nil
}

func checkURL(u *url.URL, allowInsecure bool) error {
	if u == nil || u.Host == "" || u.User != nil {
		return errors.New("invalid URL")
	}
	if u.Scheme == "https" {
		return nil
	}
	if allowInsecure && u.Scheme == "http" {
		return nil
	}
	return fmt.Errorf("refusing URL with unsupported scheme %q", u.Scheme)
}

func (e *Engine) resolveReleaseURL(refRaw string) (string, error) {
	base, err := url.Parse(e.Config.ManifestURL)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(refRaw)
	if err != nil {
		return "", err
	}
	resolved := base.ResolveReference(ref)
	if err := checkURL(resolved, e.Config.AllowInsecureHTTP); err != nil {
		return "", err
	}
	return resolved.String(), nil
}

func safeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "invalid-url"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func (e *Engine) fetchBytes(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "avari-cluster-updater")
	if e.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+e.authToken)
	}
	resp, err := e.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", safeURL(rawURL), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: status %d", safeURL(rawURL), resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("GET %s: response exceeds limit", safeURL(rawURL))
	}
	return data, nil
}

func (e *Engine) downloadFile(ctx context.Context, rawURL, dest string, limit int64) (int64, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", "avari-cluster-updater")
	if e.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+e.authToken)
	}
	resp, err := e.Client.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("download artifact: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("download artifact: status %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, limit+1))
	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(dest)
		return 0, "", copyErr
	}
	if closeErr != nil {
		os.Remove(dest)
		return 0, "", closeErr
	}
	if n > limit {
		os.Remove(dest)
		return 0, "", errors.New("artifact exceeds configured size limit")
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

func rootedPath(root, abs string) string {
	if root == "/" {
		return abs
	}
	return filepath.Join(root, strings.TrimPrefix(abs, "/"))
}

func (e *Engine) currentVersion() (string, error) {
	versionPath := filepath.Join(rootedPath(e.Config.Root, e.Config.Prefix), "current", "VERSION")
	b, err := os.ReadFile(versionPath)
	if err != nil {
		return "", fmt.Errorf("read installed version: %w", err)
	}
	v := strings.TrimSpace(string(b))
	if !ValidVersion(v) {
		return "", fmt.Errorf("installed version %q is invalid", v)
	}
	return v, nil
}

func (e *Engine) commandEnv(from, to, bundleDir string) []string {
	return append(os.Environ(),
		"AVARI_UPDATE_FROM="+from,
		"AVARI_UPDATE_TO="+to,
		"AVARI_UPDATE_VERSION="+to,
		"AVARI_UPDATE_BUNDLE="+bundleDir,
		"AVARI_UPDATE_ROOT="+e.Config.Root,
		"AVARI_UPDATE_PREFIX="+e.Config.Prefix,
	)
}

func (e *Engine) runCommand(ctx context.Context, env []string, name string, args ...string) error {
	cctx, cancel := context.WithTimeout(ctx, e.Config.CommandTimeoutDuration())
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	cmd.Env = env
	cmd.Stdout = e.Stderr
	cmd.Stderr = e.Stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("%s timed out after %s", filepath.Base(name), e.Config.CommandTimeoutDuration())
		}
		return fmt.Errorf("%s failed: %w", filepath.Base(name), err)
	}
	return nil
}

func (e *Engine) acceptsUpgrade(m *Manifest, from, to string) bool {
	if len(m.AcceptedPairs) == 0 {
		return e.Compat.AcceptsUpgrade(from, to)
	}
	for _, p := range m.AcceptedPairs {
		if p.From == from && p.To == to && (p.Upgrade == "verified" || p.Upgrade == "verified-synthetic") {
			return true
		}
	}
	return false
}

func (e *Engine) runCommands(ctx context.Context, label string, cmds [][]string, env []string) error {
	for i, cmd := range cmds {
		if err := e.runCommand(ctx, env, cmd[0], cmd[1:]...); err != nil {
			return fmt.Errorf("%s[%d]: %w", label, i, err)
		}
	}
	return nil
}

// Run performs one check or apply cycle. It always updates the local state file
// with the outcome and never stores downloaded artifacts or secrets in it.
func (e *Engine) Run(ctx context.Context, apply bool, requestedVersion string, force bool) (res Result, err error) {
	if e.Now == nil {
		e.Now = time.Now
	}
	if requestedVersion != "" && !ValidVersion(requestedVersion) {
		return res, fmt.Errorf("invalid requested version %q", requestedVersion)
	}
	lock, err := AcquireLock(e.Config.LockFile)
	if err != nil {
		return res, err
	}
	defer ReleaseLock(lock)

	state, err := LoadState(e.Config.StateFile)
	if err != nil {
		return res, err
	}
	checkedAt := e.Now().UTC()
	defer func() {
		state.LastCheckedAt = checkedAt.Format(time.RFC3339)
		if err != nil {
			state.LastResult = "error"
			state.LastError = err.Error()
		} else {
			if res.Status != "" {
				state.LastResult = res.Status
			}
			state.LastError = ""
		}
		if saveErr := SaveState(e.Config.StateFile, state); saveErr != nil && err == nil {
			err = fmt.Errorf("save state: %w", saveErr)
		}
	}()

	current, err := e.currentVersion()
	if err != nil {
		return res, err
	}
	res.Current = current

	manifestBytes, err := e.fetchBytes(ctx, e.Config.ManifestURL, maxManifestSize)
	if err != nil {
		return res, err
	}
	sigBytes, err := e.fetchBytes(ctx, e.Config.SignatureURL, ed25519.SignatureSize+1024)
	if err != nil {
		return res, err
	}
	if err := VerifyManifest(e.PublicKey, manifestBytes, sigBytes); err != nil {
		return res, err
	}
	manifest, err := ParseManifest(manifestBytes)
	if err != nil {
		return res, err
	}
	if manifest.Channel != e.Config.Channel {
		return res, fmt.Errorf("manifest channel %q does not match configured channel %q", manifest.Channel, e.Config.Channel)
	}
	if requestedVersion != "" && manifest.Release != requestedVersion {
		return res, fmt.Errorf("release manifest offers %s, not requested version %s", manifest.Release, requestedVersion)
	}
	res.Available = manifest.Release

	cmp, err := CompareVersions(manifest.Release, current)
	if err != nil {
		return res, err
	}
	if cmp <= 0 && (cmp < 0 || !force) {
		state.LastAvailable = ""
		res.Status = "up-to-date"
		return res, nil
	}
	state.LastAvailable = manifest.Release
	if !apply {
		res.Status = "update-available"
		return res, nil
	}
	if !e.acceptsUpgrade(manifest, current, manifest.Release) {
		return res, fmt.Errorf("upgrade pair %s -> %s is not accepted in compatibility matrix", current, manifest.Release)
	}
	artifact, err := SelectArtifact(manifest, e.Config.OS, e.Config.Arch)
	if err != nil {
		return res, err
	}
	artifactURL, err := e.resolveReleaseURL(artifact.URL)
	if err != nil {
		return res, err
	}
	if err := os.MkdirAll(e.Config.StagingDir, 0700); err != nil {
		return res, err
	}
	tempDir, err := os.MkdirTemp(e.Config.StagingDir, "update-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(tempDir)
	artifactPath := filepath.Join(tempDir, "bundle.tar.gz")
	n, sum, err := e.downloadFile(ctx, artifactURL, artifactPath, e.Config.MaxArtifactBytes)
	if err != nil {
		return res, err
	}
	if n != artifact.Size {
		return res, fmt.Errorf("artifact size mismatch: got %d, expected %d", n, artifact.Size)
	}
	if !strings.EqualFold(sum, artifact.SHA256) {
		return res, errors.New("artifact sha256 mismatch")
	}
	bundleDir := filepath.Join(tempDir, "bundle")
	if err := ExtractBundle(artifactPath, bundleDir); err != nil {
		return res, err
	}
	if err := ValidateBundle(bundleDir); err != nil {
		return res, err
	}

	compatPath := e.Config.CompatFile
	if len(manifest.AcceptedPairs) > 0 {
		// The signed manifest carries the compatibility matrix of the release
		// being installed, so a server does not need a newer local compat.json
		// before it can accept a pair added in this release.
		compatPath = filepath.Join(tempDir, "compat.json")
		compatData, err := json.Marshal(Compat{
			Schema:            1,
			Release:           manifest.Release,
			NodeStorageSchema: manifest.NodeStorageSchema,
			AcceptedPairs:     manifest.AcceptedPairs,
		})
		if err != nil {
			return res, err
		}
		if err := os.WriteFile(compatPath, compatData, 0600); err != nil {
			return res, err
		}
	}
	baseArgs := []string{
		"--from", current,
		"--to", manifest.Release,
		"--bundle", bundleDir,
		"--prefix", e.Config.Prefix,
		"--root", e.Config.Root,
		"--compat", compatPath,
	}
	env := e.commandEnv(current, manifest.Release, bundleDir)
	dryArgs := append(append([]string{}, baseArgs...), "--dry-run")
	if err := e.runCommand(ctx, env, e.Config.UpgradeScript, dryArgs...); err != nil {
		return res, err
	}
	if err := e.runCommands(ctx, "pre_apply_commands", e.Config.PreApplyCommands, env); err != nil {
		return res, err
	}
	applyArgs := append(append([]string{}, baseArgs...), "--activate")
	if err := e.runCommand(ctx, env, e.Config.UpgradeScript, applyArgs...); err != nil {
		return res, err
	}
	state.LastAppliedVersion = manifest.Release
	if err := e.runCommands(ctx, "post_apply_commands", e.Config.PostApplyCommands, env); err != nil {
		return res, err
	}
	if err := e.runCommands(ctx, "healthcheck_commands", e.Config.HealthcheckCommands, env); err != nil {
		return res, err
	}
	state.LastAvailable = ""
	res.Status = "applied"
	res.Applied = true
	return res, nil
}
