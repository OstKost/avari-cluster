package main

import (
	"errors"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var errUnsafeIdentity = errors.New("unsafe runtime identity file")

// Walk from a trusted directory. Validate and read the same descriptor,
// rejecting links, writable ancestors, special files and oversized inputs.
func readIdentityAt(root int, name string, uid uint32, secret bool) ([]byte, error) {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." {
		return nil, errUnsafeIdentity
	}
	parts := strings.Split(name, "/")
	parent := root
	defer func() {
		if parent != root {
			unix.Close(parent)
		}
	}()
	for _, part := range parts[:len(parts)-1] {
		fd, err := unix.Openat(parent, part, unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_RDONLY, 0)
		if err != nil {
			return nil, errUnsafeIdentity
		}
		if parent != root {
			unix.Close(parent)
		}
		parent = fd
		var st unix.Stat_t
		if unix.Fstat(fd, &st) != nil || st.Uid != uid || st.Mode&0022 != 0 {
			return nil, errUnsafeIdentity
		}
	}
	fd, err := unix.Openat(parent, filepath.Base(name), unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, errUnsafeIdentity
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	var st unix.Stat_t
	const limit = 1 << 20
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uid || st.Nlink != 1 || st.Mode&0022 != 0 || secret && st.Mode&0077 != 0 || st.Size <= 0 || st.Size > limit {
		return nil, errUnsafeIdentity
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) != st.Size {
		clear(data)
		return nil, errUnsafeIdentity
	}
	return data, nil
}

func readIdentity(path string, secret bool) ([]byte, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errUnsafeIdentity
	}
	root, err := unix.Open("/", unix.O_DIRECTORY|unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer unix.Close(root)
	return readIdentityAt(root, path[1:], 0, secret)
}
