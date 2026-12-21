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
	ok, e := s.AcceptDirectory("lab", 7, [32]byte{42})
	check(e)
	if !ok {
		t.Fatal("missing discovery baseline")
	}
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
		if version != 10 {
			t.Fatal(version)
		}
		ok, e := s.AcceptDirectory("lab", 6, [32]byte{42})
		check(e)
		if ok {
			t.Fatal("discovery rollback after migration")
		}
		ok, e = s.AcceptDirectory("lab", 7, [32]byte{41})
		check(e)
		if ok {
			t.Fatal("discovery fork after migration")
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

func TestAuditRemoteReplay(t *testing.T) {
	ctx := t.Context()
	s, err := Open(filepath.Join(t.TempDir(), "replica.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cmd := profiles.Command{OwnerID: "b", ProfileID: "p", OperationID: "op", Kind: profiles.Create, Protocol: "awg"}
	actor := sha256.Sum256([]byte("actor"))
	if _, err := s.AcceptVerified(ctx, cmd, []byte("signed"), actor); err != nil {
		t.Fatal(err)
	}
	p, err := profiles.Decide("b", nil, cmd)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.ImportDecision(ctx, "b", "op", Decision{Status: DecisionAccepted, Profile: &p}); err != nil {
			t.Fatal(err)
		}
		if err := s.ImportRuntimeConfirmation(ctx, "b", "op", p); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.Audit(ctx, "op", 0, 10)
	if err != nil || len(events) != 3 {
		t.Fatal(events, err)
	}
	for i, stage := range []string{"admission", "import-decision", "import-runtime"} {
		if events[i].Stage != stage || events[i].Actor != fmt.Sprintf("%x", actor) {
			t.Fatal(events)
		}
	}
}

func TestAuditOwnerRejection(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if err := record(t.Context(), s.db, cmd, "", "import-decision", "Rejected"); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Audit(t.Context(), "op", 0, 10)
	if err != nil || len(rows) != 1 || rows[0].Outcome != "Rejected" {
		t.Fatal(rows, err)
	}
}

func TestUpgradeAuditV6PreservesCursor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.db")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(path)
	check(err)
	_, err = s.db.Exec("DROP TABLE operation_audit;" + auditSchema + `
 INSERT INTO operation_audit VALUES(8,'time','op','p','o','a','revoke','runtime','Applied');
 UPDATE sqlite_sequence SET seq=15 WHERE name='operation_audit';
 PRAGMA user_version=6;`)
	check(err)
	check(s.Close())
	s, err = Open(path)
	check(err)
	defer s.Close()
	var count int
	check(s.db.QueryRow(`SELECT count(*) FROM operation_audit INDEXED BY audit_lookup WHERE sequence=8 AND at='time' AND operation='op' AND profile='p' AND owner='o' AND actor='a' AND action='revoke' AND stage='runtime' AND outcome='Applied'`).Scan(&count))
	if count != 1 {
		t.Fatal("audit row changed")
	}
	const insert = "INSERT INTO operation_audit(operation,profile,owner,actor,action,stage,outcome) VALUES('op2','p','o','a',?,'runtime','Applied')"
	result, err := s.db.Exec(insert, "rotate")
	check(err)
	id, err := result.LastInsertId()
	check(err)
	if id != 16 {
		t.Fatalf("cursor reset: %d", id)
	}
	if _, err = s.db.Exec(insert, "unknown"); err == nil {
		t.Fatal("invalid audit action accepted")
	}
}
