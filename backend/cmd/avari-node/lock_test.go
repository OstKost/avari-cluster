package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDataDirectoryExclusiveToNode(t *testing.T) {
	dir := t.TempDir()
	first, e := lockNode(dir, "a")
	if e != nil {
		t.Fatal(e)
	}
	if second, e := lockNode(dir, "a"); e == nil {
		second.Close()
		t.Fatal("concurrent writer accepted")
	}
	if e := first.Close(); e != nil {
		t.Fatal(e)
	}
	if other, e := lockNode(dir, "b"); e == nil {
		other.Close()
		t.Fatal("directory reassigned")
	}
}

func TestNodeLockRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "other")
	if err := os.WriteFile(target, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "node.id")); err != nil {
		t.Fatal(err)
	}
	if f, err := lockNode(dir, "node"); err == nil {
		f.Close()
		t.Fatal("followed symlink")
	}
	if data, err := os.ReadFile(target); err != nil || len(data) != 0 {
		t.Fatal("modified unrelated file")
	}
}

func TestQuarantinedOwnerCannotStart(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "node.id"), []byte("b"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "quarantine"), 0700); err != nil {
		t.Fatal(err)
	}
	if f, err := lockNode(dir, "b"); err == nil {
		f.Close()
		t.Fatal("quarantined owner started")
	}
}
