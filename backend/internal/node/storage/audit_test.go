package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestAuditAtomicRetryAndRecovery(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "node.db")
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	s, e := Open(path)
	check(e)
	cmd := profiles.Command{OperationID: "canary-op", ProfileID: "canary-profile", OwnerID: "canary-owner", Protocol: "awg", Kind: profiles.Create}
	actor := sha256.Sum256([]byte("actor"))
	accept := func() { _, e := s.AcceptVerified(ctx, cmd, []byte("canary-envelope"), actor); check(e) }
	accept()
	accept()
	_, e = s.db.Exec("CREATE TRIGGER stop_audit BEFORE INSERT ON operation_audit BEGIN SELECT RAISE(ABORT,'no audit'); END")
	check(e)
	if _, e := s.Decide(ctx, cmd.OwnerID, cmd.OperationID); e == nil {
		t.Fatal("decision committed without audit")
	}
	op, e := s.Get(ctx, cmd.OperationID)
	check(e)
	if op.Status != AcceptedLocally {
		t.Fatal(op.Status)
	}
	_, e = s.db.Exec("DROP TRIGGER stop_audit")
	check(e)
	decision, e := s.Decide(ctx, cmd.OwnerID, cmd.OperationID)
	check(e)
	check(s.Close())
	s, e = Open(path)
	check(e)
	defer s.Close()
	accept()
	_, e = s.Decide(ctx, cmd.OwnerID, cmd.OperationID)
	check(e)
	check(s.ConfirmRecovered(ctx, cmd.OperationID, *decision.Profile))
	check(s.ConfirmRuntime(ctx, cmd.OperationID, *decision.Profile))
	rows, e := s.Audit(ctx, cmd.OperationID, 0, 10)
	check(e)
	if len(rows) != 3 {
		t.Fatalf("events %+v", rows)
	}
	for i, want := range []string{"admission", "decision", "recovery"} {
		r := rows[i]
		if r.Stage != want || r.Actor != fmt.Sprintf("%x", actor) || r.At == "" || r.Profile != fmt.Sprintf("%x", sha256.Sum256([]byte(cmd.ProfileID))) {
			t.Fatalf("event %+v", r)
		}
	}
	raw, e := json.Marshal(rows)
	check(e)
	if strings.Contains(string(raw), "canary") {
		t.Fatal("sensitive data in audit")
	}
	page, e := s.Audit(ctx, cmd.OperationID, rows[0].Sequence, 1)
	check(e)
	if len(page) != 1 || page[0] != rows[1] {
		t.Fatal("incorrect page")
	}
	if _, e := s.Audit(ctx, "", 0, 10); !errors.Is(e, profiles.ErrInvalid) {
		t.Fatal(e)
	}
}

func TestAuditMigrationRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	ctx := context.Background()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	s, e := Open(path)
	check(e)
	cmd := profiles.Command{OperationID: "old", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	_, e = s.AcceptSigned(ctx, cmd, []byte("historical"))
	check(e)
	// Simulate v4 and a name collision in the second migration statement.
	_, e = s.db.Exec("DROP TRIGGER publish_confirmation; DROP TABLE confirmed_feed; DROP TABLE confirmed_remote; DROP TABLE confirmed_progress; DROP TABLE operation_audit; CREATE INDEX audit_lookup ON operations(status); PRAGMA user_version=4")
	check(e)
	check(s.Close())
	if failed, e := Open(path); e == nil {
		failed.Close()
		t.Fatal("expected index collision")
	}
	db, e := sql.Open("sqlite", path)
	check(e)
	var version, tables int
	check(db.QueryRow("PRAGMA user_version").Scan(&version))
	check(db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='operation_audit'").Scan(&tables))
	if version != 4 || tables != 0 {
		t.Fatalf("partial migration %d %d", version, tables)
	}
	_, e = db.Exec("DROP INDEX audit_lookup")
	check(e)
	check(db.Close())
	for range 2 {
		s, e = Open(path)
		check(e)
		check(s.db.QueryRow("PRAGMA user_version").Scan(&version))
		if version != 9 {
			t.Fatal(version)
		}
		var bad int
		check(s.db.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&bad))
		if bad != 0 {
			t.Fatal("foreign key violations")
		}
		_, e = s.Decide(ctx, "b", "old")
		check(e)
		entries, e := s.Audit(ctx, "old", 0, 10)
		check(e)
		if len(entries) != 1 || entries[0].Stage != "decision" || entries[0].Actor != "" {
			t.Fatalf("historical attribution: %+v", entries)
		}
		check(s.Close())
	}
}

func TestAuditV6PreservesHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.db.Exec("DROP TABLE operation_audit;" + auditSchema + "PRAGMA user_version=6;")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cmd := profiles.Command{OperationID: "old", OwnerID: "b", ProfileID: "p", Kind: profiles.Create, Protocol: "awg"}
	if err = db.RecordDenial(ctx, cmd, "admission", "Denied"); err != nil {
		t.Fatal(err)
	}
	before, err := db.Audit(ctx, "old", 0, 10)
	if err != nil || len(before) != 1 {
		t.Fatal(before, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cmd.Kind = profiles.Block
	cmd.Protocol = ""
	cmd.ExpectedVersion = 1
	if err = db.RecordDenial(ctx, cmd, "admission", "Denied"); err != nil {
		t.Fatal(err)
	}
	after, err := db.Audit(ctx, "old", 0, 10)
	if err != nil || len(after) != 2 || after[0] != before[0] || after[1].Sequence <= before[0].Sequence || after[1].Action != "block" {
		t.Fatal(after, err)
	}
}

func TestRuntimeFailureMigrationAndRollback(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "owner.db")
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	s, e := Open(path)
	check(e)
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Kind: profiles.Create, Protocol: "awg"}
	_, e = s.Accept(ctx, cmd)
	check(e)
	d, e := s.Decide(ctx, "b", "op")
	check(e)
	old := strings.NewReplacer(",'Failed'", "", "user_version=9", "user_version=8").Replace(auditV9)
	_, e = s.db.Exec(old)
	check(e)
	check(s.Close())
	s, e = Open(path)
	check(e)
	defer s.Close()
	_, e = s.db.Exec("CREATE TRIGGER stop_failure BEFORE INSERT ON operation_audit BEGIN SELECT RAISE(ABORT,'no audit'); END")
	check(e)
	if s.FailRuntime(ctx, "op", *d.Profile) == nil {
		t.Fatal("failure committed without audit")
	}
	op, e := s.Get(ctx, "op")
	check(e)
	if op.Status != Applying {
		t.Fatal(op.Status)
	}
	_, e = s.db.Exec("DROP TRIGGER stop_failure")
	check(e)
	for range 2 {
		check(s.FailRuntime(ctx, "op", *d.Profile))
	}
	if s.ConfirmRecovered(ctx, "op", *d.Profile) == nil {
		t.Fatal("late success accepted")
	}
	events, e := s.Audit(ctx, "op", 0, 10)
	check(e)
	if len(events) < 2 || events[len(events)-2].Outcome != "Applying" || events[len(events)-1].Outcome != "Failed" {
		t.Fatal(events)
	}
}
