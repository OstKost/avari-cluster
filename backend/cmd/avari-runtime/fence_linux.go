package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Check from the root down so an unprivileged user cannot replace a
// previously checked component, redirecting a writer to a different lock.
func trustedDirectory(path string, private bool) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return false
	}
	dir := "/"
	for _, part := range strings.Split(path[1:], "/") {
		dir = filepath.Join(dir, part)
		st, err := os.Lstat(dir)
		if err != nil || !st.IsDir() || st.Sys().(*syscall.Stat_t).Uid != 0 || st.Mode().Perm()&0022 != 0 || private && dir == path && st.Mode().Perm()&0077 != 0 {
			return false
		}
	}
	return true
}

// All adapters share one profile namespace, even with disjoint DB files.
func lockState(path string) (*os.File, error) {
	f, err := exclusive(path, syscall.O_DIRECTORY)
	if err != nil {
		return nil, err
	}
	// Maintenance owns this directory until an operator explicitly releases
	// it. Only a confirmed absence permits recovery or adapter startup.
	if _, err := os.Lstat(filepath.Join(path, "maintenance")); !os.IsNotExist(err) {
		f.Close()
		return nil, os.ErrPermission
	}
	return f, nil
}

func exclusive(path string, flags int) (*os.File, error) {
	f, err := os.OpenFile(path, flags|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Keep the lock inode across restarts. Unlinking it would allow a contender
// to lock a different inode while the previous writer still holds its fd.
func lockSocket(path string) (*os.File, error) {
	if filepath.Clean(path) != path {
		return nil, os.ErrInvalid
	}
	// Do not adopt an unmarked legacy endpoint, even if it looks stale.
	// The upgrade procedure must retire legacy writers before first use.
	flags := os.O_RDWR
	if _, e := os.Lstat(path); os.IsNotExist(e) {
		flags |= os.O_CREATE
	}
	f, err := exclusive(path+".lock", flags)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		f.Close()
		return nil, os.ErrPermission
	}
	if err = clearStale(path); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Called under the endpoint lock in a trusted directory. A live listener
// is always a conflict. Non-cooperating privileged writers must be stopped
// by the service manager before startup, including during upgrades.
func clearStale(path string) error {
	old, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || old.Mode()&os.ModeSocket == 0 {
		return os.ErrExist
	}
	c, err := net.DialTimeout("unix", path, time.Second)
	if err == nil {
		c.Close()
		return os.ErrExist
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return err
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(old, current) {
		return os.ErrExist
	}
	return os.Remove(path)
}
