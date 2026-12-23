package main

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"filippo.io/age"
)

var invalid = errors.New("invalid or incomplete offline backup")

var databases = []string{"node/operations.db", "node/trust.db", "node/auth.db", "node/admin.db", "runtime/runtime.db", "runtime/hy2.db", "runtime/mieru.db", "runtime/vless.db", "runtime/cascade.db"}

func entries() []string {
	files := []string{"node/node.id"}
	for _, db := range databases {
		files = append(files, db, db+"-wal")
	}
	return files
}

func complete(seen map[string]bool) bool {
	if !seen["node/node.id"] || !seen[databases[0]] || !seen[databases[1]] {
		return false
	}
	runtime := false
	for _, db := range databases {
		if seen[db+"-wal"] && !seen[db] {
			return false
		}
		runtime = runtime || strings.HasPrefix(db, "runtime/") && seen[db]
	}
	return runtime
}

func regular(path string) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		f.Close()
		return nil, invalid
	}
	return f, nil
}

func lock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }

func backup(node, state, out, owner string, r *age.X25519Recipient) (string, error) {
	for _, path := range []string{node, state, state + "/maintenance", state + "/node-paused"} {
		st, e := os.Lstat(path)
		if e != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
			return "", invalid
		}
	}
	id, e := regular(filepath.Join(node, "node.id"))
	if e != nil {
		return "", e
	}
	defer id.Close()
	rt, e := os.Open(state)
	if e != nil {
		return "", e
	}
	defer rt.Close()
	if lock(id) != nil || lock(rt) != nil {
		return "", invalid
	}
	got, e := io.ReadAll(io.LimitReader(id, 129))
	if e != nil || owner == "" || len(owner) > 128 || string(got) != owner {
		return "", invalid
	}
	if _, e = id.Seek(0, 0); e != nil {
		return "", e
	}
	dir := filepath.Dir(out)
	tmp, e := os.CreateTemp(dir, ".owner-*.age")
	if e != nil {
		return "", e
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	sum := sha256.New()
	enc, e := age.Encrypt(io.MultiWriter(tmp, sum), r)
	if e != nil {
		return "", e
	}
	tw := tar.NewWriter(enc)
	seen := map[string]bool{}
	for _, name := range entries() {
		root, base, _ := strings.Cut(name, "/")
		folder := node
		if root == "runtime" {
			folder = state
		}
		path := filepath.Join(folder, base)
		if strings.HasSuffix(base, ".db") {
			if _, e := os.Lstat(path + "-journal"); !os.IsNotExist(e) {
				return "", invalid
			}
		}
		f := id
		if base != "node.id" {
			f, e = regular(path)
			if os.IsNotExist(e) {
				continue
			}
			if e != nil {
				return "", e
			}
			defer f.Close()
		}
		st, e := f.Stat()
		if e != nil || st.Size() == 0 && !strings.HasSuffix(base, "-wal") {
			return "", invalid
		}
		if e = tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: st.Size(), Typeflag: tar.TypeReg}); e != nil {
			return "", e
		}
		if _, e = io.CopyN(tw, f, st.Size()); e != nil {
			return "", e
		}
		seen[name] = true
	}
	if !complete(seen) {
		return "", invalid
	}
	for _, finish := range []func() error{tw.Close, enc.Close, tmp.Sync, tmp.Close} {
		if e = finish(); e != nil {
			return "", e
		}
	}
	if e = os.Link(tmp.Name(), out); e != nil {
		return "", e
	}
	if e = os.Remove(tmp.Name()); e != nil {
		return "", e
	}
	d, e := os.Open(dir)
	if e != nil {
		return "", e
	}
	defer d.Close()
	if e = d.Sync(); e != nil {
		return "", e
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// Restore only to a new quarantine directory. Never activate a service.
func restore(src, dst, owner, digest string, key *age.X25519Identity) error {
	f, e := regular(src)
	if e != nil {
		return e
	}
	defer f.Close()
	sum := sha256.New()
	if _, e = io.Copy(sum, f); e != nil || hex.EncodeToString(sum.Sum(nil)) != digest {
		return invalid
	}
	if _, e = f.Seek(0, 0); e != nil {
		return e
	}
	sum.Reset()
	plain, e := age.Decrypt(io.TeeReader(f, sum), key)
	if e != nil {
		return invalid
	}
	if e = os.Mkdir(dst, 0700); e != nil {
		return e
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(dst)
		}
	}()
	for _, dir := range []string{"runtime", "runtime/maintenance", "runtime/maintenance/quarantine", "runtime/node-paused", "node", "node/quarantine"} {
		if e = os.Mkdir(filepath.Join(dst, dir), 0700); e != nil {
			return e
		}
	}
	allowed := map[string]bool{}
	for _, name := range entries() {
		allowed[name] = true
	}
	seen := map[string]bool{}
	tr := tar.NewReader(plain)
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil || h.Typeflag != tar.TypeReg || !allowed[h.Name] || seen[h.Name] {
			return invalid
		}
		if h.Name == "node/node.id" && (h.Size < 1 || h.Size > 128) {
			return invalid
		}
		file, e := os.OpenFile(filepath.Join(dst, h.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = io.CopyN(file, tr, h.Size)
		if e == nil {
			e = file.Sync()
		}
		closeErr := file.Close()
		if e != nil || closeErr != nil {
			return invalid
		}
		seen[h.Name] = true
	}
	// Consume the authenticated final age chunk even at a tar block boundary.
	n, e := io.Copy(io.Discard, plain)
	if e != nil || n != 0 || !complete(seen) || hex.EncodeToString(sum.Sum(nil)) != digest {
		return invalid
	}
	id, e := os.ReadFile(filepath.Join(dst, "node/node.id"))
	if e != nil || string(id) != owner {
		return invalid
	}
	ok = true
	return nil
}
