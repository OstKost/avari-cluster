package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/managed"
)

func TestInventoryCoverage(t *testing.T) {
	for protocol, name := range databases {
		t.Run(protocol, func(t *testing.T) {
			dir := t.TempDir()
			group := &managed.Group{Adapters: map[string]managed.Adapter{protocol: nil}}
			path := filepath.Join(dir, name)
			write := func(p string) {
				t.Helper()
				if err := os.WriteFile(p, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if trackStores(group, dir).complete() {
				t.Fatal("missing active store")
			}
			write(path)
			gate := trackStores(group, dir)
			if !gate.complete() {
				t.Fatal("clean inventory rejected")
			}
			for other, file := range databases {
				if other == protocol {
					continue
				}
				for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
					orphan := filepath.Join(dir, file+suffix)
					if err := os.Symlink("missing", orphan); err != nil {
						t.Fatal(err)
					}
					if gate.complete() {
						t.Fatal("ignored disabled store", file, suffix)
					}
					if err := os.Remove(orphan); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := os.Rename(path, path+".old"); err != nil {
				t.Fatal(err)
			}
			write(path)
			if gate.complete() {
				t.Fatal("accepted replaced database")
			}
		})
	}
}
