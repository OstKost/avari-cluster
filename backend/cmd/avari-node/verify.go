package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
)

func verifyRuntime(ctx context.Context, c config) error {
	dir, err := os.Lstat(c.DataDir)
	if err != nil || !dir.IsDir() || dir.Mode().Perm()&0077 != 0 || !filepath.IsAbs(c.DataDir) || !filepath.IsAbs(c.Socket) || len(c.Node) == 0 || len(c.Node) > 128 {
		return errors.New("invalid verification configuration")
	}
	f, err := os.OpenFile(filepath.Join(c.DataDir, "node.id"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return errors.New("missing node identity")
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("node lock unavailable")
	}
	id, err := io.ReadAll(io.LimitReader(f, 129))
	if err != nil || string(id) != c.Node {
		return errors.New("node identity mismatch")
	}
	path := filepath.Join(c.DataDir, "operations.db")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("missing operations database")
	}
	expected, err := storage.MaintenanceSnapshot(ctx, path, c.Node)
	if err != nil {
		return errors.New("cannot establish settled owner state")
	}
	client := runtimeport.NewClient(c.Socket)
	caps, err := client.Capabilities(ctx)
	if err != nil {
		return errors.New("runtime unavailable")
	}
	for _, p := range expected {
		if !slices.Contains(caps.Protocols, p.Protocol) {
			return errors.New("missing runtime protocol")
		}
		actual, err := client.Observe(ctx, p.ID)
		if err != nil || actual == nil || *actual != p {
			return errors.New("owner profile missing, divergent or unreadable")
		}
	}
	n, err := client.ProfileCount(ctx)
	if err != nil {
		return errors.New("runtime inventory unavailable")
	}
	if n != int64(len(expected)) {
		return errors.New("runtime profile count mismatch")
	}
	fmt.Printf("verified %d local owner profiles\n", len(expected))
	return nil
}
