package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/OstKost/avari-cluster/backend/internal/managed"
)

var databases = map[string]string{
	"awg": "runtime.db", "hy2": "hy2.db", "mieru": "mieru.db", "vless": "vless.db",
}

var errInventory = errors.New("incomplete runtime inventory")

// Only offline verification requires complete coverage. Keep serving
// revocations on enabled adapters if a disabled store is discovered.
type inventoryGate struct {
	*managed.Group
	dir    string
	opened map[string]os.FileInfo
}

func trackStores(group *managed.Group, dir string) *inventoryGate {
	g := &inventoryGate{Group: group, dir: dir, opened: make(map[string]os.FileInfo)}
	for protocol := range group.Adapters {
		if name, ok := databases[protocol]; ok {
			info, err := os.Lstat(filepath.Join(dir, name))
			if err == nil && info.Mode().IsRegular() {
				g.opened[protocol] = info
			}
		}
	}
	return g
}

func (g *inventoryGate) complete() bool {
	if len(g.opened) == 0 || len(g.opened) != len(g.Adapters) {
		return false
	}
	for protocol, name := range databases {
		path := filepath.Join(g.dir, name)
		if initial, ok := g.opened[protocol]; ok {
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, initial) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
				return false
			}
			continue
		}
		// An orphaned journal may contain committed state. Never open a
		// disabled SQLite database, migrate it or attempt automatic cleanup.
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			if _, err := os.Lstat(path + suffix); !os.IsNotExist(err) {
				return false
			}
		}
	}
	return true
}

func (g *inventoryGate) ProfileCount(ctx context.Context) (int64, error) {
	if !g.complete() {
		return 0, errInventory
	}
	n, err := g.Group.ProfileCount(ctx)
	if err != nil || !g.complete() {
		return 0, errInventory
	}
	return n, nil
}
