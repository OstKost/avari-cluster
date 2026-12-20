package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVaultKeyOutsideState(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	if err := os.MkdirAll(filepath.Join(state, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(state, alias); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"state/key", "state/nested/key", "alias/nested/key", "key"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, make([]byte, 32), 0600); err != nil {
			t.Fatal(err)
		}
		if outsideState(state, path) != (name == "key") {
			t.Errorf("unexpected key location verdict for %s", name)
		}
	}
}
