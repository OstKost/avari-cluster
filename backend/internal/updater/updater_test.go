package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type releaseServer struct {
	t           *testing.T
	mu          sync.Mutex
	files       map[string][]byte
	server      *httptest.Server
	hits        map[string]int
	requireAuth string
}

func newReleaseServer(t *testing.T) *releaseServer {
	t.Helper()
	rs := &releaseServer{t: t, files: make(map[string][]byte), hits: make(map[string]int)}
	rs.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rs.mu.Lock()
		rs.hits[r.URL.Path]++
		data, ok := rs.files[r.URL.Path]
		requireAuth := rs.requireAuth
		rs.mu.Unlock()
		if requireAuth != "" && r.Header.Get("Authorization") != "Bearer "+requireAuth {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(rs.server.Close)
	return rs
}

func (rs *releaseServer) set(path string, data []byte) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.files[path] = data
}

func (rs *releaseServer) hit(path string) int {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.hits[path]
}

type testEnv struct {
	root        string
	configPath  string
	config      *Config
	logPath     string
	upgradePath string
	pubFile     string
	priv        ed25519.PrivateKey
}

func writeTestFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func makeBundleArchive(t *testing.T, version string, extra map[string][]byte) []byte {
	t.Helper()
	dir := t.TempDir()
	files := map[string][]byte{
		"avari-node":            []byte("node-" + version),
		"avari-runtime":         []byte("runtime-" + version),
		"avari-collector":       []byte("collector-" + version),
		"avari-probe":           []byte("probe-" + version),
		"avari-auth":            []byte("auth-" + version),
		"avari-bot":             []byte("bot-" + version),
		"avari-cluster-updater": []byte("updater-" + version),
	}
	for k, v := range extra {
		files[k] = v
	}
	var sums bytes.Buffer
	for _, name := range []string{"avari-auth", "avari-bot", "avari-cluster-updater", "avari-collector", "avari-node", "avari-probe", "avari-runtime"} {
		data, ok := files[name]
		if !ok {
			continue
		}
		writeTestFile(t, filepath.Join(dir, name), data, 0755)
		fmt.Fprintf(&sums, "%s  %s\n", HashBytes(data), name)
	}
	writeTestFile(t, filepath.Join(dir, "SHA256SUMS"), sums.Bytes(), 0644)
	var out bytes.Buffer
	gw := gzip.NewWriter(&out)
	tw := tar.NewWriter(gw)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		hdr := &tar.Header{Name: entry.Name(), Mode: 0755, Size: int64(len(data))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func makeTraversalArchive(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	gw := gzip.NewWriter(&out)
	tw := tar.NewWriter(gw)
	data := []byte("evil")
	if err := tw.WriteHeader(&tar.Header{Name: "../evil", Mode: 0755, Size: int64(len(data))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func newTestEnv(t *testing.T, current string) *testEnv {
	t.Helper()
	tmp := t.TempDir()
	privPEM, pubPEM, err := GenerateKeyPairPEM()
	if err != nil {
		t.Fatal(err)
	}
	priv, err := ParsePrivateKeyPEM(privPEM)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(tmp, "root")
	prefix := "/usr/local/libexec/avari"
	writeTestFile(t, filepath.Join(root, "usr/local/libexec/avari/current/VERSION"), []byte(current+"\n"), 0644)
	pubFile := filepath.Join(tmp, "release-public-key.pem")
	writeTestFile(t, pubFile, pubPEM, 0644)
	logPath := filepath.Join(tmp, "commands.log")
	t.Setenv("AVARI_TEST_LOG", logPath)
	upgradePath := filepath.Join(tmp, "upgrade.sh")
	script := "#!/bin/sh\nprintf 'upgrade %s\\n' \"$*\" >> \"$AVARI_TEST_LOG\"\n"
	writeTestFile(t, upgradePath, []byte(script), 0755)
	compat := Compat{
		Schema:            1,
		Release:           "0.2.0",
		NodeStorageSchema: 9,
		AcceptedPairs: []CompatPair{
			{From: "0.1.0", To: "0.2.0", Upgrade: "verified"},
			{From: "0.2.0", To: "0.2.0", Upgrade: "verified-synthetic"},
			{From: "0.2.0", To: "0.1.0", Upgrade: "not-verified", Rollback: "verified"},
		},
	}
	compatPath := filepath.Join(tmp, "compat.json")
	compatData, _ := json.Marshal(compat)
	writeTestFile(t, compatPath, compatData, 0644)
	cfg := &Config{
		ManifestURL:       "https://example.invalid/release-manifest.json",
		PublicKeyFile:     pubFile,
		Channel:           "stable",
		StateFile:         filepath.Join(tmp, "state/state.json"),
		StagingDir:        filepath.Join(tmp, "cache"),
		Root:              root,
		Prefix:            prefix,
		CompatFile:        compatPath,
		UpgradeScript:     upgradePath,
		AllowInsecureHTTP: true,
		OS:                "linux",
		Arch:              "arm64",
		HTTPTimeout:       "10s",
		CommandTimeout:    "10s",
	}
	return &testEnv{root: root, config: cfg, logPath: logPath, upgradePath: upgradePath, pubFile: pubFile, priv: priv}
}

func (te *testEnv) engine(t *testing.T) *Engine {
	t.Helper()
	if err := te.config.Normalize(); err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(te.config)
	if err != nil {
		t.Fatal(err)
	}
	e.Stderr = io.Discard
	return e
}

func (te *testEnv) configFile(t *testing.T) string {
	t.Helper()
	if te.configPath != "" {
		return te.configPath
	}
	path := filepath.Join(t.TempDir(), "config.json")
	raw, err := json.Marshal(te.config)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, raw, 0600)
	te.configPath = path
	return path
}

func (te *testEnv) publish(t *testing.T, rs *releaseServer, version, channel string, archive []byte, mutate func(*Manifest)) {
	t.Helper()
	dir := t.TempDir()
	fileName := fmt.Sprintf("avari-%s-linux-arm64.tar.gz", version)
	writeTestFile(t, filepath.Join(dir, fileName), archive, 0644)
	compat, err := LoadCompat(te.config.CompatFile)
	if err != nil {
		t.Fatal(err)
	}
	m, manifestBytes, err := BuildManifest(version, channel, rs.server.URL, dir, compat, 0, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(m)
		manifestBytes, err = json.MarshalIndent(m, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		manifestBytes = append(manifestBytes, '\n')
	}
	rs.set("/release-manifest.json", manifestBytes)
	rs.set("/release-manifest.json.sig", SignManifest(te.priv, manifestBytes))
	rs.set("/"+fileName, archive)
}

func (te *testEnv) configureRelease(rs *releaseServer) {
	te.config.ManifestURL = rs.server.URL + "/release-manifest.json"
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatal(err)
	}
	return string(b)
}

func TestApplyUpdateSuccessWithHooks(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	rs := newReleaseServer(t)
	te.configureRelease(rs)
	archive := makeBundleArchive(t, "0.2.0", nil)
	te.publish(t, rs, "0.2.0", "stable", archive, nil)
	hook := func(label string) []string {
		return []string{"/bin/sh", "-c", fmt.Sprintf("printf '%s %%s %%s\\n' \"$AVARI_UPDATE_FROM\" \"$AVARI_UPDATE_TO\" >> \"$AVARI_TEST_LOG\"", label)}
	}
	te.config.PreApplyCommands = [][]string{hook("pre")}
	te.config.PostApplyCommands = [][]string{hook("post")}
	te.config.HealthcheckCommands = [][]string{hook("health")}
	res, err := te.engine(t).Run(context.Background(), true, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.Status != "applied" || res.Current != "0.1.0" || res.Available != "0.2.0" {
		t.Fatalf("unexpected result: %+v", res)
	}
	log := readLog(t, te.logPath)
	lines := strings.Split(strings.TrimSpace(log), "\n")
	if len(lines) != 5 {
		t.Fatalf("unexpected command log:\n%s", log)
	}
	if !strings.HasPrefix(lines[0], "upgrade ") || !strings.Contains(lines[0], "--dry-run") {
		t.Fatalf("first command should be upgrade dry-run: %s", lines[0])
	}
	if lines[1] != "pre 0.1.0 0.2.0" || lines[3] != "post 0.1.0 0.2.0" || lines[4] != "health 0.1.0 0.2.0" {
		t.Fatalf("unexpected hook order: %v", lines)
	}
	if !strings.Contains(lines[2], "--activate") || strings.Contains(lines[2], "--dry-run") {
		t.Fatalf("apply command should activate without dry-run: %s", lines[2])
	}
	st, err := LoadState(te.config.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	if st.LastAppliedVersion != "0.2.0" || st.LastResult != "applied" || st.LastError != "" {
		t.Fatalf("unexpected state: %+v", st)
	}
	info, err := os.Stat(te.config.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("state file must be private: %o", info.Mode().Perm())
	}
}

func TestCheckReportsAvailableWithoutDownloading(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	rs := newReleaseServer(t)
	te.configureRelease(rs)
	archive := makeBundleArchive(t, "0.2.0", nil)
	te.publish(t, rs, "0.2.0", "stable", archive, nil)
	res, err := te.engine(t).Run(context.Background(), false, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "update-available" || res.Applied {
		t.Fatalf("unexpected result: %+v", res)
	}
	if rs.hit("/avari-0.2.0-linux-arm64.tar.gz") != 0 {
		t.Fatal("check must not download the artifact")
	}
	if readLog(t, te.logPath) != "" {
		t.Fatal("check must not run upgrade or hooks")
	}
}

func TestRejectsInvalidSignature(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	rs := newReleaseServer(t)
	te.configureRelease(rs)
	archive := makeBundleArchive(t, "0.2.0", nil)
	te.publish(t, rs, "0.2.0", "stable", archive, nil)
	rs.set("/release-manifest.json.sig", make([]byte, ed25519.SignatureSize))
	_, err := te.engine(t).Run(context.Background(), true, "", false)
	if err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("expected signature error, got %v", err)
	}
	if readLog(t, te.logPath) != "" {
		t.Fatal("upgrade must not run on invalid signature")
	}
	st, _ := LoadState(te.config.StateFile)
	if !strings.Contains(st.LastError, "signature") {
		t.Fatalf("state should record failure: %+v", st)
	}
}

func TestRejectsArtifactHashMismatch(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	rs := newReleaseServer(t)
	te.configureRelease(rs)
	archive := makeBundleArchive(t, "0.2.0", nil)
	te.publish(t, rs, "0.2.0", "stable", archive, func(m *Manifest) {
		m.Artifacts[0].SHA256 = strings.Repeat("0", 64)
	})
	_, err := te.engine(t).Run(context.Background(), true, "", false)
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("expected sha256 error, got %v", err)
	}
	if readLog(t, te.logPath) != "" {
		t.Fatal("upgrade must not run on hash mismatch")
	}
}

func TestRejectsTraversalArchive(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	rs := newReleaseServer(t)
	te.configureRelease(rs)
	archive := makeTraversalArchive(t)
	te.publish(t, rs, "0.2.0", "stable", archive, nil)
	_, err := te.engine(t).Run(context.Background(), true, "", false)
	if err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("expected unsafe archive error, got %v", err)
	}
	if readLog(t, te.logPath) != "" {
		t.Fatal("upgrade must not run on unsafe archive")
	}
}

func TestRejectsIncompatiblePair(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	rs := newReleaseServer(t)
	te.configureRelease(rs)
	te.config.CompatFile = filepath.Join(t.TempDir(), "compat.json")
	writeTestFile(t, te.config.CompatFile, []byte(`{"schema":1,"node_storage_schema":9,"accepted_pairs":[]}`), 0644)
	archive := makeBundleArchive(t, "0.2.0", nil)
	te.publish(t, rs, "0.2.0", "stable", archive, nil)
	_, err := te.engine(t).Run(context.Background(), true, "", false)
	if err == nil || !strings.Contains(err.Error(), "not accepted") {
		t.Fatalf("expected compat error, got %v", err)
	}
	if rs.hit("/avari-0.2.0-linux-arm64.tar.gz") != 0 {
		t.Fatal("artifact must not be downloaded before compat check")
	}
}

func TestAuthTokenFileIsSentAndPrivate(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	rs := newReleaseServer(t)
	rs.requireAuth = "synthetic-token"
	te.configureRelease(rs)
	tokenFile := filepath.Join(t.TempDir(), "release-token")
	writeTestFile(t, tokenFile, []byte("synthetic-token\n"), 0600)
	te.config.AuthTokenFile = tokenFile
	te.publish(t, rs, "0.2.0", "stable", makeBundleArchive(t, "0.2.0", nil), nil)
	res, err := te.engine(t).Run(context.Background(), false, "", false)
	if err != nil || res.Status != "update-available" {
		t.Fatalf("authenticated check failed: result=%+v err=%v", res, err)
	}
	if err := os.Chmod(tokenFile, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEngine(te.config); err == nil || !strings.Contains(err.Error(), "auth token") {
		t.Fatalf("world-readable token must be rejected, got %v", err)
	}
}

func TestManifestAcceptedPairOverridesStaleLocalCompat(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	rs := newReleaseServer(t)
	te.configureRelease(rs)
	te.publish(t, rs, "0.2.0", "stable", makeBundleArchive(t, "0.2.0", nil), nil)
	writeTestFile(t, te.config.CompatFile, []byte(`{"schema":1,"node_storage_schema":9,"accepted_pairs":[]}`), 0644)
	res, err := te.engine(t).Run(context.Background(), true, "", false)
	if err != nil || res.Status != "applied" {
		t.Fatalf("signed manifest pair should be accepted: result=%+v err=%v", res, err)
	}
	log := readLog(t, te.logPath)
	if !strings.Contains(log, "--compat ") || !strings.Contains(log, "--activate") {
		t.Fatalf("upgrade should receive signed compat matrix: %s", log)
	}
}

func TestUpToDateDowngradeAndForce(t *testing.T) {
	t.Run("up-to-date", func(t *testing.T) {
		te := newTestEnv(t, "0.2.0")
		rs := newReleaseServer(t)
		te.configureRelease(rs)
		te.publish(t, rs, "0.2.0", "stable", makeBundleArchive(t, "0.2.0", nil), nil)
		res, err := te.engine(t).Run(context.Background(), true, "", false)
		if err != nil || res.Status != "up-to-date" || res.Applied {
			t.Fatalf("unexpected result=%+v err=%v", res, err)
		}
		if readLog(t, te.logPath) != "" {
			t.Fatal("upgrade must not run")
		}
	})
	t.Run("older manifest refused", func(t *testing.T) {
		te := newTestEnv(t, "0.2.0")
		rs := newReleaseServer(t)
		te.configureRelease(rs)
		te.publish(t, rs, "0.1.0", "stable", makeBundleArchive(t, "0.1.0", nil), nil)
		res, err := te.engine(t).Run(context.Background(), true, "", false)
		if err != nil || res.Status != "up-to-date" || res.Applied {
			t.Fatalf("unexpected result=%+v err=%v", res, err)
		}
	})
	t.Run("force reinstalls accepted pair", func(t *testing.T) {
		te := newTestEnv(t, "0.2.0")
		rs := newReleaseServer(t)
		te.configureRelease(rs)
		te.publish(t, rs, "0.2.0", "stable", makeBundleArchive(t, "0.2.0", nil), nil)
		res, err := te.engine(t).Run(context.Background(), true, "", true)
		if err != nil || res.Status != "applied" || !res.Applied {
			t.Fatalf("unexpected result=%+v err=%v", res, err)
		}
	})
}

func TestChannelAndRequestedVersionValidation(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	rs := newReleaseServer(t)
	te.configureRelease(rs)
	te.publish(t, rs, "0.2.0", "rc", makeBundleArchive(t, "0.2.0", nil), nil)
	_, err := te.engine(t).Run(context.Background(), false, "", false)
	if err == nil || !strings.Contains(err.Error(), "channel") {
		t.Fatalf("expected channel error, got %v", err)
	}
	te.config.Channel = "rc"
	_, err = te.engine(t).Run(context.Background(), false, "0.3.0", false)
	if err == nil || !strings.Contains(err.Error(), "requested version") {
		t.Fatalf("expected requested version error, got %v", err)
	}
}

func TestPreApplyFailureAbortsUpgrade(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	rs := newReleaseServer(t)
	te.configureRelease(rs)
	te.publish(t, rs, "0.2.0", "stable", makeBundleArchive(t, "0.2.0", nil), nil)
	te.config.PreApplyCommands = [][]string{{"/bin/sh", "-c", "exit 7"}}
	_, err := te.engine(t).Run(context.Background(), true, "", false)
	if err == nil || !strings.Contains(err.Error(), "pre_apply_commands") {
		t.Fatalf("expected pre hook error, got %v", err)
	}
	log := readLog(t, te.logPath)
	if strings.Contains(log, "--activate") {
		t.Fatalf("upgrade must not be activated after failed pre-hook: %s", log)
	}
}

func TestConfigAndKeysValidation(t *testing.T) {
	te := newTestEnv(t, "0.1.0")
	cfgPath := te.configFile(t)
	if _, err := LoadConfig(cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cfgPath, 0666); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(cfgPath); err == nil {
		t.Fatal("world-writable config must be rejected")
	}
	if err := os.Chmod(cfgPath, 0600); err != nil {
		t.Fatal(err)
	}
	te.config.ManifestURL = "http://example.invalid/release-manifest.json"
	te.config.AllowInsecureHTTP = false
	if err := te.config.Normalize(); err == nil {
		t.Fatal("plain HTTP manifest must be rejected")
	}
	privPEM, pubPEM, err := GenerateKeyPairPEM()
	if err != nil {
		t.Fatal(err)
	}
	priv, err := ParsePrivateKeyPEM(privPEM)
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`{"schema":1}`)
	sig := SignManifest(priv, manifest)
	pub, err := ParsePublicKeyPEM(pubPEM)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyManifest(pub, manifest, sig); err != nil {
		t.Fatal(err)
	}
	if err := VerifyManifest(pub, []byte(`{"schema":2}`), sig); err == nil {
		t.Fatal("modified manifest must fail verification")
	}
}

func TestVersionComparison(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.2.0", -1},
		{"0.2.0", "0.2.0", 0},
		{"0.2.0", "0.2.0-rc.1", 1},
		{"0.2.0-rc.2", "0.2.0-rc.1", 1},
		{"0.2.0-rc.10", "0.2.0-rc.2", 1},
		{"0.2.0-rc.1", "0.2.0-beta.9", 1},
	}
	for _, tc := range cases {
		got, err := CompareVersions(tc.a, tc.b)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Fatalf("CompareVersions(%q,%q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
	for _, bad := range []string{"", "1.2", "v1.2.3", "1.2.3/../../x"} {
		if ValidVersion(bad) {
			t.Fatalf("version %q must be invalid", bad)
		}
	}
}

func TestValidateBundleRejectsUnexpectedComponent(t *testing.T) {
	dir := t.TempDir()
	for _, name := range requiredComponents {
		writeTestFile(t, filepath.Join(dir, name), []byte(name), 0755)
	}
	var sums strings.Builder
	for _, name := range requiredComponents {
		fmt.Fprintf(&sums, "%s  %s\n", HashBytes([]byte(name)), name)
	}
	fmt.Fprintf(&sums, "%s  ../evil\n", strings.Repeat("0", 64))
	writeTestFile(t, filepath.Join(dir, "SHA256SUMS"), []byte(sums.String()), 0644)
	if err := ValidateBundle(dir); err == nil {
		t.Fatal("expected traversal rejection")
	}
}

func TestManifestBuildAndParse(t *testing.T) {
	dir := t.TempDir()
	name := "avari-0.2.0-linux-" + runtime.GOARCH + ".tar.gz"
	data := []byte("archive")
	writeTestFile(t, filepath.Join(dir, name), data, 0644)
	compat := &Compat{Schema: 1, NodeStorageSchema: 9, AcceptedPairs: []CompatPair{{From: "0.1.0", To: "0.2.0", Upgrade: "verified"}}}
	m, raw, err := BuildManifest("0.2.0", "stable", "https://github.com/o/r/releases/download/v0.2.0", dir, compat, 0, time.Unix(0, 0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Artifacts) != 1 || m.Artifacts[0].SHA256 != HashBytes(data) || m.Artifacts[0].Size != int64(len(data)) {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	if len(m.AcceptedPairs) != 1 || m.AcceptedPairs[0].From != "0.1.0" {
		t.Fatalf("accepted pairs missing: %+v", m)
	}
	parsed, err := ParseManifest(raw)
	if err != nil || parsed.Release != "0.2.0" {
		t.Fatalf("parse failed: %v %+v", err, parsed)
	}
	raw = bytes.Replace(raw, []byte(`"schema": 1`), []byte(`"schema": 9`), 1)
	if _, err := ParseManifest(raw); err == nil {
		t.Fatal("unsupported schema must be rejected")
	}
}
