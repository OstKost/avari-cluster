package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestStateFence(t *testing.T) {
	dir := t.TempDir()
	first, err := lockState(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if other, err := lockState(dir); err == nil {
		other.Close()
		t.Fatal("second state writer")
	}
}

func TestSocketFence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	first, err := lockSocket(path)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := lockSocket(path); err == nil {
		other.Close()
		t.Fatal("second writer before bind")
	}
	first.Close()
	live, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	live.SetUnlinkOnClose(false)
	defer live.Close()
	if other, err := lockSocket(path); err == nil {
		other.Close()
		t.Fatal("unlocked live listener replaced")
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatal(err)
	}
	live.Close()
	recovered, err := lockSocket(path)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("stale socket not cleared")
	}
}

func TestSocketFenceRejectsFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if f, err := lockSocket(path); err == nil {
		f.Close()
		t.Fatal("file replaced")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
		t.Fatal("file changed")
	}
}

func TestUnmarkedStaleSocketRequiresMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
	for i := 0; i < 2; i++ {
		if f, err := lockSocket(path); err == nil {
			f.Close()
			t.Fatal("unmarked endpoint adopted")
		}
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatal(err)
	}
}

func TestQuarantineBlocksWriter(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "maintenance", "quarantine"), 0700); err != nil {
		t.Fatal(err)
	}
	if f, err := lockState(dir); err == nil {
		f.Close()
		t.Fatal("quarantined runtime started")
	}
}

func TestMaintenanceBlocksWriter(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "maintenance")
	if err := os.Mkdir(marker, 0700); err != nil {
		t.Fatal(err)
	}
	denied := func() {
		t.Helper()
		if f, err := lockState(dir); err == nil {
			f.Close()
			t.Fatal("writer accepted during maintenance")
		}
	}
	denied()
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", marker); err != nil {
		t.Fatal(err)
	}
	denied()
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	f, err := lockState(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}
