package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeygenManifestSignVerify(t *testing.T) {
	dir := t.TempDir()
	priv := filepath.Join(dir, "release-private-key.pem")
	pub := filepath.Join(dir, "release-public-key.pem")
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"keygen", "--out-private", priv, "--out-public", pub}, &stdout, &stderr); code != 0 {
		t.Fatalf("keygen failed: %d %s", code, stderr.String())
	}
	info, err := os.Stat(priv)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("private key mode=%o", info.Mode().Perm())
	}
	artifactDir := filepath.Join(dir, "dist")
	if err := os.MkdirAll(artifactDir, 0755); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(artifactDir, "avari-0.2.0-linux-arm64.tar.gz")
	if err := os.WriteFile(artifact, []byte("synthetic-bundle"), 0644); err != nil {
		t.Fatal(err)
	}
	compat := filepath.Join(dir, "compat.json")
	if err := os.WriteFile(compat, []byte(`{"schema":1,"node_storage_schema":9,"accepted_pairs":[]}`), 0644); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "release-manifest.json")
	stdout.Reset()
	stderr.Reset()
	code := run(context.Background(), []string{
		"manifest", "--version", "0.2.0", "--channel", "stable",
		"--artifact-dir", artifactDir, "--base-url", "https://example.invalid/releases/v0.2.0",
		"--compat-file", compat, "--out", manifest,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("manifest failed: %d %s", code, stderr.String())
	}
	sig := manifest + ".sig"
	stdout.Reset()
	stderr.Reset()
	if code := run(context.Background(), []string{"sign-manifest", "--key-file", priv, "--in", manifest, "--out", sig}, &stdout, &stderr); code != 0 {
		t.Fatalf("sign failed: %d %s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run(context.Background(), []string{"verify-manifest", "--public-key-file", pub, "--in", manifest, "--signature", sig}, &stdout, &stderr); code != 0 {
		t.Fatalf("verify failed: %d %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "OK") {
		t.Fatalf("unexpected verify output: %q", stdout.String())
	}
}
