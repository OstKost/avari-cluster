package updater

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	ManifestSchema  = 1
	maxManifestSize = 1 << 20
	maxKeySize      = 16 << 10
)

var (
	sha256RE = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	archRE   = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
)

type Artifact struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type Manifest struct {
	Schema            int          `json:"schema"`
	Release           string       `json:"release"`
	Channel           string       `json:"channel"`
	PublishedAt       string       `json:"published_at"`
	NodeStorageSchema int          `json:"node_storage_schema"`
	AcceptedPairs     []CompatPair `json:"accepted_pairs,omitempty"`
	Artifacts         []Artifact   `json:"artifacts"`
}

func ParseManifest(data []byte) (*Manifest, error) {
	if len(data) == 0 || len(data) > maxManifestSize {
		return nil, errors.New("manifest size is out of range")
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	if m.Schema != ManifestSchema {
		return nil, fmt.Errorf("unsupported manifest schema %d", m.Schema)
	}
	if !ValidVersion(m.Release) {
		return nil, fmt.Errorf("invalid release version %q", m.Release)
	}
	if strings.TrimSpace(m.Channel) == "" {
		return nil, errors.New("manifest channel is required")
	}
	if m.PublishedAt != "" {
		if _, err := time.Parse(time.RFC3339, m.PublishedAt); err != nil {
			return nil, fmt.Errorf("invalid published_at: %w", err)
		}
	}
	if m.NodeStorageSchema <= 0 {
		return nil, errors.New("manifest node_storage_schema must be positive")
	}
	for i, p := range m.AcceptedPairs {
		if !ValidVersion(p.From) || !ValidVersion(p.To) {
			return nil, fmt.Errorf("accepted_pairs[%d] has invalid version", i)
		}
	}
	if len(m.Artifacts) == 0 {
		return nil, errors.New("manifest has no artifacts")
	}
	seen := make(map[string]bool)
	for i := range m.Artifacts {
		a := &m.Artifacts[i]
		if a.OS == "" || a.Arch == "" {
			return nil, fmt.Errorf("artifact %d is missing os or arch", i)
		}
		if strings.TrimSpace(a.URL) == "" {
			return nil, fmt.Errorf("artifact %d is missing url", i)
		}
		if !sha256RE.MatchString(a.SHA256) {
			return nil, fmt.Errorf("artifact %d has invalid sha256", i)
		}
		if a.Size <= 0 {
			return nil, fmt.Errorf("artifact %d has invalid size", i)
		}
		a.SHA256 = strings.ToLower(a.SHA256)
		key := a.OS + "/" + a.Arch
		if seen[key] {
			return nil, fmt.Errorf("duplicate artifact for %s", key)
		}
		seen[key] = true
	}
	return &m, nil
}

func SelectArtifact(m *Manifest, goos, goarch string) (*Artifact, error) {
	for i := range m.Artifacts {
		a := &m.Artifacts[i]
		if a.OS == goos && a.Arch == goarch {
			return a, nil
		}
	}
	return nil, fmt.Errorf("manifest has no artifact for %s/%s", goos, goarch)
}

func GenerateKeyPairPEM() (privatePEM, publicPEM []byte, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	derPriv, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, nil, err
	}
	derPub, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, nil, err
	}
	privatePEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: derPriv})
	publicPEM = pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: derPub})
	return privatePEM, publicPEM, nil
}

func ParsePrivateKeyPEM(data []byte) (ed25519.PrivateKey, error) {
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" || len(strings.TrimSpace(string(rest))) != 0 {
		return nil, errors.New("expected one Ed25519 PKCS#8 private key")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	priv, ok := k.(ed25519.PrivateKey)
	if !ok || len(priv) != ed25519.PrivateKeySize {
		return nil, errors.New("expected Ed25519 private key")
	}
	return priv, nil
}

func ParsePublicKeyPEM(data []byte) (ed25519.PublicKey, error) {
	if block, rest := pem.Decode(data); block != nil && len(strings.TrimSpace(string(rest))) == 0 {
		if block.Type != "PUBLIC KEY" {
			return nil, errors.New("expected PUBLIC KEY PEM block")
		}
		k, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, err
		}
		pub, ok := k.(ed25519.PublicKey)
		if !ok || len(pub) != ed25519.PublicKeySize {
			return nil, errors.New("expected Ed25519 public key")
		}
		return pub, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err == nil && len(raw) == ed25519.PublicKeySize {
		return ed25519.PublicKey(raw), nil
	}
	return nil, errors.New("expected Ed25519 public key PEM or base64 raw key")
}

func ReadPrivateKeyFile(path string) (ed25519.PrivateKey, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("signing key must be a private regular file (0600)")
	}
	if info.Size() <= 0 || info.Size() > maxKeySize {
		return nil, errors.New("signing key size is out of range")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParsePrivateKeyPEM(b)
}

func ReadPublicKeyFile(path string) (ed25519.PublicKey, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("public key must be a regular file")
	}
	if info.Size() <= 0 || info.Size() > maxKeySize {
		return nil, errors.New("public key size is out of range")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParsePublicKeyPEM(b)
}

func SignManifest(priv ed25519.PrivateKey, manifest []byte) []byte {
	return ed25519.Sign(priv, manifest)
}

func VerifyManifest(pub ed25519.PublicKey, manifest, signature []byte) error {
	if len(signature) != ed25519.SignatureSize {
		return errors.New("invalid manifest signature size")
	}
	if !ed25519.Verify(pub, manifest, signature) {
		return errors.New("manifest signature verification failed")
	}
	return nil
}

func BuildManifest(version, channel, baseURL, artifactDir string, compat *Compat, nodeSchema int, publishedAt time.Time) (*Manifest, []byte, error) {
	if !ValidVersion(version) {
		return nil, nil, fmt.Errorf("invalid version %q", version)
	}
	if strings.TrimSpace(channel) == "" {
		return nil, nil, errors.New("channel is required")
	}
	if compat == nil || compat.Schema != 1 {
		return nil, nil, errors.New("compat matrix is required")
	}
	if nodeSchema == 0 {
		nodeSchema = compat.NodeStorageSchema
	}
	if nodeSchema <= 0 {
		return nil, nil, errors.New("node storage schema must be positive")
	}
	base, err := url.Parse(baseURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, nil, fmt.Errorf("invalid base URL %q", baseURL)
	}
	entries, err := os.ReadDir(artifactDir)
	if err != nil {
		return nil, nil, err
	}
	prefix := "avari-" + version + "-linux-"
	artifacts := make([]Artifact, 0, 2)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".tar.gz") {
			continue
		}
		arch := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".tar.gz")
		if !archRE.MatchString(arch) {
			return nil, nil, fmt.Errorf("invalid artifact architecture in %q", name)
		}
		fullPath := filepath.Join(artifactDir, name)
		info, err := os.Stat(fullPath)
		if err != nil {
			return nil, nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, nil, fmt.Errorf("artifact %q is not a regular file", name)
		}
		sum, size, err := fileSHA256(fullPath)
		if err != nil {
			return nil, nil, err
		}
		artifacts = append(artifacts, Artifact{
			OS:     "linux",
			Arch:   arch,
			URL:    strings.TrimRight(baseURL, "/") + "/" + name,
			SHA256: sum,
			Size:   size,
		})
	}
	if len(artifacts) == 0 {
		return nil, nil, fmt.Errorf("no artifacts matching avari-%s-linux-*.tar.gz in %s", version, artifactDir)
	}
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].Arch < artifacts[j].Arch })
	m := &Manifest{
		Schema:            ManifestSchema,
		Release:           version,
		Channel:           channel,
		PublishedAt:       publishedAt.UTC().Format(time.RFC3339),
		NodeStorageSchema: nodeSchema,
		AcceptedPairs:     append([]CompatPair(nil), compat.AcceptedPairs...),
		Artifacts:         artifacts,
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	b = append(b, '\n')
	if _, err := ParseManifest(b); err != nil {
		return nil, nil, err
	}
	return m, b, nil
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
