package main

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestIdentityDescriptors(t *testing.T) {
	dir := t.TempDir()
	root, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	path := func(name string) string { return filepath.Join(dir, name) }
	check(os.Mkdir(path("trusted"), 0700))
	check(os.WriteFile(path("trusted/key"), []byte("private"), 0600))
	check(os.Symlink(path("trusted/key"), path("link")))
	check(os.Symlink(path("trusted"), path("alias")))
	check(unix.Mkfifo(path("pipe"), 0600))
	read := func(name string, private bool, want bool) {
		t.Helper()
		data, e := readIdentityAt(int(root.Fd()), name, uint32(os.Getuid()), private)
		if (e == nil) != want || want && string(data) != "private" || !want && len(data) != 0 {
			t.Fatalf("unexpected identity result for %q: %v", name, e)
		}
	}
	read("trusted/key", true, true)
	for _, name := range []string{"link", "alias/key", "pipe", "trusted", "../key", "/etc/key", "trusted/../trusted/key"} {
		read(name, false, false)
	}
	check(os.Chmod(path("trusted"), 0777))
	read("trusted/key", true, false)
	check(os.Chmod(path("trusted"), 0700))
	check(os.Chmod(path("trusted/key"), 0644))
	read("trusted/key", false, true)
	read("trusted/key", true, false)
	check(os.Link(path("trusted/key"), path("hard")))
	read("trusted/key", false, false)
}
