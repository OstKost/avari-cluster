package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"filippo.io/age"
	_ "modernc.org/sqlite"
)

func TestOfflineRoundTrip(t *testing.T) {
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	dir := t.TempDir()
	node, rt := filepath.Join(dir, "node"), filepath.Join(dir, "runtime")
	for _, p := range []string{node, rt, rt + "/maintenance", rt + "/node-paused"} {
		check(os.Mkdir(p, 0700))
	}
	check(os.WriteFile(node+"/node.id", []byte("b"), 0600))
	check(os.WriteFile(rt+"/key", []byte("excluded-vault-key"), 0600))
	for _, path := range []string{node + "/operations.db", node + "/trust.db", node + "/auth.db", node + "/admin.db", rt + "/mieru.db", rt + "/cascade.db"} {
		db, e := sql.Open("sqlite", path)
		check(e)
		_, e = db.Exec("CREATE TABLE sample (value TEXT); INSERT INTO sample VALUES ('synthetic-private-record')")
		check(e)
		check(db.Close())
	}
	// Keep committed pages in the WAL without any concurrent mutations.
	wal, e := sql.Open("sqlite", node+"/operations.db")
	check(e)
	defer wal.Close()
	_, e = wal.Exec("PRAGMA journal_mode=WAL; INSERT INTO sample VALUES ('wal-only')")
	check(e)
	if st, e := os.Stat(node + "/operations.db-wal"); e != nil || st.Size() == 0 {
		t.Fatal("missing test WAL")
	}
	key, e := age.GenerateX25519Identity()
	check(e)
	archive := dir + "/backup.age"
	create := func() (string, error) { return backup(node, rt, archive, "b", key.Recipient()) }
	for _, path := range []string{rt, node + "/node.id"} {
		f, e := os.Open(path)
		check(e)
		check(syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
		if _, e = create(); e == nil {
			t.Fatal("writer accepted")
		}
		check(f.Close())
	}
	check(os.Symlink(rt+"/key", rt+"/hy2.db"))
	if _, e = create(); e == nil {
		t.Fatal("symlink accepted")
	}
	check(os.Remove(rt + "/hy2.db"))
	digest, e := create()
	check(e)
	if _, e = create(); e == nil {
		t.Fatal("overwritten")
	}
	raw, e := os.ReadFile(archive)
	check(e)
	if bytes.Contains(raw, []byte("synthetic-private-record")) {
		t.Fatal("plaintext")
	}
	stage := dir + "/stage"
	other, e := age.GenerateX25519Identity()
	check(e)
	if restore(archive, stage, "b", digest, other) == nil || restore(archive, stage, "other", digest, key) == nil {
		t.Fatal("wrong identity accepted")
	}
	check(restore(archive, stage, "b", digest, key))
	for _, p := range []string{"runtime/maintenance/quarantine", "node/quarantine"} {
		if st, e := os.Stat(stage + "/" + p); e != nil || !st.IsDir() {
			t.Fatalf("missing quarantine %s: %v", p, e)
		}
	}
	if os.Remove(stage+"/runtime/maintenance") == nil {
		t.Fatal("ordinary maintenance released an unverified restore")
	}
	if compareCurrent(stage+"/node", stage+"/runtime", stage, "b") == nil {
		t.Fatal("self comparison")
	}
	if compareCurrent(node, rt, stage, "wrong") == nil {
		t.Fatal("wrong owner")
	}
	for _, path := range []string{node + "/node.id", rt, stage + "/node/node.id", stage + "/runtime"} {
		f, e := os.Open(path)
		check(e)
		check(syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
		if compareCurrent(node, rt, stage, "b") == nil {
			t.Fatal("busy writer accepted")
		}
		check(f.Close())
	}
	for _, name := range []string{"node/trust.db", "node/auth.db", "node/admin.db", "runtime/mieru.db", "node/operations.db-wal"} {
		path := stage + "/" + name
		check(os.Rename(path, path+".saved"))
		if compareCurrent(node, rt, stage, "b") == nil {
			t.Fatal("missing entry accepted")
		}
		check(os.Rename(path+".saved", path))
	}
	check(compareCurrent(node, rt, stage, "b"))
	stale := dir + "/stale"
	check(restore(archive, stale, "b", digest, key))
	_, e = wal.Exec("INSERT INTO sample VALUES ('later-revocation')")
	check(e)
	if compareCurrent(node, rt, stale, "b") == nil {
		t.Fatal("stale WAL accepted")
	}
	if os.Remove(stale+"/runtime/maintenance") == nil {
		t.Fatal("stale copy released")
	}
	if restore(archive, stage, "b", digest, key) == nil {
		t.Fatal("replaced existing destination")
	}
	if _, e = os.Stat(stage + "/runtime/key"); !os.IsNotExist(e) {
		t.Fatal("key restored")
	}
	for _, p := range []string{"runtime/maintenance", "runtime/node-paused", "node/node.id", "node/trust.db", "node/operations.db"} {
		_, e = os.Stat(stage + "/" + p)
		check(e)
	}
	db, e := sql.Open("sqlite", stage+"/runtime/mieru.db?mode=ro")
	check(e)
	defer db.Close()
	var value string
	check(db.QueryRow("SELECT value FROM sample").Scan(&value))
	if value != "synthetic-private-record" {
		t.Fatal("data mismatch")
	}
	recovered, e := sql.Open("sqlite", stage+"/node/operations.db")
	check(e)
	defer recovered.Close()
	check(recovered.QueryRow("SELECT value FROM sample WHERE value='wal-only'").Scan(&value))
	raw[len(raw)-1] ^= 1
	check(os.WriteFile(archive, raw, 0600))
	if restore(archive, dir+"/bad", "b", digest, key) == nil {
		t.Fatal("corrupt backup accepted")
	}
	if restore(archive, dir+"/bad", "b", fmt.Sprintf("%x", sha256.Sum256(raw)), key) == nil {
		t.Fatal("tampered ciphertext accepted")
	}
	if _, e := os.Lstat(dir + "/bad"); !os.IsNotExist(e) {
		t.Fatal("partial output retained")
	}
}
