package updater

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	maxBundleFiles = 32
	maxBundleBytes = int64(2 << 30)
)

var (
	requiredComponents = []string{"avari-node", "avari-runtime", "avari-collector", "avari-probe"}
	optionalComponents = []string{"avari-auth", "avari-bot", "avari-backup", "avari-membership", "avari-cluster-updater"}
)

func allowedComponent(name string) bool {
	for _, n := range requiredComponents {
		if n == name {
			return true
		}
	}
	for _, n := range optionalComponents {
		if n == name {
			return true
		}
	}
	return false
}

// ExtractBundle unpacks a flat release bundle archive into destDir, rejecting
// path traversal, links, devices and oversized or unexpected entries.
func ExtractBundle(archivePath, destDir string) error {
	if err := os.MkdirAll(destDir, 0700); err != nil {
		return err
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open bundle archive: %w", err)
	}
	defer gzr.Close()
	tr := tar.NewReader(gzr)
	seen := make(map[string]bool)
	var total int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read bundle archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("bundle archive contains unsupported entry %q", hdr.Name)
		}
		name := hdr.Name
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
			return fmt.Errorf("unsafe bundle entry %q", name)
		}
		clean := path.Clean(name)
		if clean != name || clean == "." || clean == ".." || strings.Contains(clean, "/") {
			return fmt.Errorf("unsafe bundle entry %q", name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate bundle entry %q", name)
		}
		if len(seen) >= maxBundleFiles {
			return errors.New("bundle archive has too many files")
		}
		if hdr.Size < 0 || hdr.Size > maxBundleBytes-total {
			return errors.New("bundle archive is too large")
		}
		total += hdr.Size
		seen[name] = true
		mode := os.FileMode(0644)
		if hdr.FileInfo().Mode().Perm()&0111 != 0 {
			mode = 0755
		}
		out, err := os.OpenFile(filepath.Join(destDir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(tr, hdr.Size+1))
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if n != hdr.Size {
			return fmt.Errorf("bundle entry %q has unexpected size", name)
		}
	}
	return nil
}

// ValidateBundle verifies SHA256SUMS and that the bundle contains exactly the
// allowed components with valid digests.
func ValidateBundle(bundleDir string) error {
	data, err := os.ReadFile(filepath.Join(bundleDir, "SHA256SUMS"))
	if err != nil {
		return fmt.Errorf("missing SHA256SUMS: %w", err)
	}
	if len(data) > 1<<20 {
		return errors.New("SHA256SUMS is too large")
	}
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return fmt.Errorf("invalid SHA256SUMS line %q", line)
		}
		hash := strings.ToLower(fields[0])
		name := fields[1]
		if !sha256RE.MatchString(hash) {
			return fmt.Errorf("invalid sha256 for %q", name)
		}
		if name == "" || filepath.Base(name) != name || strings.Contains(name, "/") {
			return fmt.Errorf("path traversal in SHA256SUMS: %q", name)
		}
		if !allowedComponent(name) {
			return fmt.Errorf("unexpected component in manifest: %q", name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate component in SHA256SUMS: %q", name)
		}
		actual, _, err := fileSHA256(filepath.Join(bundleDir, name))
		if err != nil {
			return fmt.Errorf("missing manifest file %q: %w", name, err)
		}
		if actual != hash {
			return fmt.Errorf("sha256 mismatch for %s", name)
		}
		seen[name] = true
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	for _, name := range requiredComponents {
		if !seen[name] {
			return fmt.Errorf("required component missing from SHA256SUMS: %s", name)
		}
	}
	entries, err := os.ReadDir(bundleDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == "SHA256SUMS" {
			continue
		}
		if !entry.Type().IsRegular() || !seen[name] {
			return fmt.Errorf("unexpected file in bundle: %q", name)
		}
	}
	return nil
}

func VerifyFileSHA256(path, expected string) error {
	actual, _, err := fileSHA256(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual, expected) {
		return errors.New("sha256 mismatch")
	}
	return nil
}

// HashBytes is a small helper used by tests and callers that need the same
// lowercase hex format as the release scripts.
func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
