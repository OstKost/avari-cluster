package main

import (
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// compareCurrent is for a fenced, still available source only. It cannot
// establish freshness from an archive alone. Keep both services stopped
// until the operator completes the handover.
func compareCurrent(node, state, dst, owner string) error {
	stagedNode, stagedState := filepath.Join(dst, "node"), filepath.Join(dst, "runtime")
	hold := filepath.Join(stagedState, "maintenance", "quarantine")
	for _, dir := range []string{node, state, dst, stagedNode, stagedState, hold, state + "/maintenance", state + "/node-paused", stagedState + "/maintenance", stagedState + "/node-paused", stagedNode + "/quarantine"} {
		st, e := os.Lstat(dir)
		if e != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
			return invalid
		}
	}
	for _, dir := range []string{node + "/quarantine", state + "/maintenance/quarantine"} {
		if _, e := os.Lstat(dir); !os.IsNotExist(e) {
			return invalid
		}
	}
	for _, dir := range []string{state, stagedState} {
		f, e := os.Open(dir)
		if e != nil {
			return invalid
		}
		defer f.Close()
		if lock(f) != nil {
			return invalid
		}
	}
	for _, dir := range []string{node, stagedNode} {
		f, e := regular(filepath.Join(dir, "node.id"))
		if e != nil {
			return invalid
		}
		defer f.Close()
		if lock(f) != nil {
			return invalid
		}
		id, e := io.ReadAll(io.LimitReader(f, 129))
		if e != nil || owner == "" || len(owner) > 128 || string(id) != owner {
			return invalid
		}
	}
	seen := map[string]bool{}
	for _, name := range entries() {
		root, base, _ := strings.Cut(name, "/")
		src := node
		if root == "runtime" {
			src = state
		}
		a, b := filepath.Join(src, base), filepath.Join(dst, name)
		if strings.HasSuffix(base, ".db") {
			for _, path := range []string{a + "-journal", b + "-journal", b + "-shm"} {
				if _, e := os.Lstat(path); !os.IsNotExist(e) {
					return invalid
				}
			}
		}
		x, xe := regular(a)
		if xe == nil {
			defer x.Close()
		}
		y, ye := regular(b)
		if ye == nil {
			defer y.Close()
		}
		if os.IsNotExist(xe) && os.IsNotExist(ye) {
			continue
		}
		if xe != nil || ye != nil {
			return invalid
		}
		hx, hy := sha256.New(), sha256.New()
		nx, xe := io.Copy(hx, x)
		ny, ye := io.Copy(hy, y)
		if xe != nil || ye != nil || nx != ny || string(hx.Sum(nil)) != string(hy.Sum(nil)) {
			return invalid
		}
		seen[name] = true
	}
	if !complete(seen) {
		return invalid
	}
	// Keep the ordinary maintenance and node-paused guards in place.
	if err := os.Remove(hold); err != nil {
		return err
	}
	return os.Remove(stagedNode + "/quarantine")
}
