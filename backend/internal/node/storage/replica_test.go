package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestOwnerDecisionImportedAfterPartitionAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	a, err := Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op-1", ProfileID: "p-1", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	if _, err := a.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = Open(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	pending, err := a.Get(ctx, cmd.OperationID)
	if err != nil || pending.Status != AcceptedLocally {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	b, err := Open(filepath.Join(dir, "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err := b.Accept(ctx, pending.Command); err != nil {
		t.Fatal(err)
	}
	decision, err := b.Decide(ctx, "node-b", cmd.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ImportDecision(ctx, "node-b", cmd.OperationID, decision); err != nil {
		t.Fatal(err)
	}
	if err := a.ImportDecision(ctx, "node-b", cmd.OperationID, decision); err != nil {
		t.Fatal(err)
	}
	profile, err := a.Profile(ctx, cmd.ProfileID)
	if err != nil || decision.Profile == nil || profile != *decision.Profile {
		t.Fatalf("profile=%+v decision=%+v err=%v", profile, decision, err)
	}
	op, err := a.Get(ctx, cmd.OperationID)
	if err != nil || op.Status != Applying {
		t.Fatalf("operation=%+v err=%v", op, err)
	}
	if _, err := a.RuntimeJob(ctx, cmd.OperationID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-owner created runtime job: %v", err)
	}
}

func TestImportRejectsWrongOwnerAndChangedDecision(t *testing.T) {
	ctx := context.Background()
	a, err := Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := a.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	profile := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	decision := Decision{Status: DecisionAccepted, Profile: &profile}
	if err := a.ImportDecision(ctx, "c", "op", decision); !errors.Is(err, profiles.ErrNotOwner) {
		t.Fatalf("wrong owner: %v", err)
	}
	if err := a.ImportDecision(ctx, "b", "op", decision); err != nil {
		t.Fatal(err)
	}
	decision.Profile = nil
	decision.Status = DecisionConflict
	if err := a.ImportDecision(ctx, "b", "op", decision); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatalf("changed decision: %v", err)
	}
}

func TestImportDefersMissingVersionAndDoesNotResurrect(t *testing.T) {
	ctx := context.Background()
	a, err := Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	create := profiles.Command{OperationID: "create", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	revoke := profiles.Command{OperationID: "revoke", ProfileID: "p", OwnerID: "b", ExpectedVersion: 1, Kind: profiles.Revoke}
	for _, cmd := range []profiles.Command{create, revoke} {
		if _, err := a.Accept(ctx, cmd); err != nil {
			t.Fatal(err)
		}
	}
	p1 := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	p2 := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 2, Revoked: true}
	if err := a.ImportDecision(ctx, "b", "revoke", Decision{Status: DecisionAccepted, Profile: &p2}); !errors.Is(err, ErrMissingPredecessor) {
		t.Fatalf("missing predecessor: %v", err)
	}
	if err := a.ImportDecision(ctx, "b", "create", Decision{Status: DecisionAccepted, Profile: &p1}); err != nil {
		t.Fatal(err)
	}
	if err := a.ImportDecision(ctx, "b", "revoke", Decision{Status: DecisionAccepted, Profile: &p2}); err != nil {
		t.Fatal(err)
	}
	if err := a.ImportDecision(ctx, "b", "create", Decision{Status: DecisionAccepted, Profile: &p1}); err != nil {
		t.Fatal(err)
	}
	actual, err := a.Profile(ctx, "p")
	if err != nil || actual != p2 {
		t.Fatalf("profile resurrected: %+v, %v", actual, err)
	}
}

func TestImportRollbackAndRetry(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	profile := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	decision := Decision{Status: DecisionAccepted, Profile: &profile}
	if _, err := store.db.Exec(`CREATE TRIGGER reject_decision BEFORE INSERT ON decisions BEGIN SELECT RAISE(ABORT, 'simulated failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.ImportDecision(ctx, "b", "op", decision); err == nil {
		t.Fatal("expected failure")
	}
	if _, err := store.Profile(ctx, "p"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("profile after rollback: %v", err)
	}
	op, err := store.Get(ctx, "op")
	if err != nil || op.Status != AcceptedLocally {
		t.Fatalf("operation after rollback: %+v, %v", op, err)
	}
	if _, err := store.db.Exec("DROP TRIGGER reject_decision"); err != nil {
		t.Fatal(err)
	}
	if err := store.ImportDecision(ctx, "b", "op", decision); err != nil {
		t.Fatal(err)
	}
}

func TestImportRejectsDifferentDesiredState(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	invalid := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "different", Version: 1}
	if err := store.ImportDecision(ctx, "b", "op", Decision{Status: DecisionAccepted, Profile: &invalid}); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatalf("invalid profile: %v", err)
	}
	if _, err := store.Profile(ctx, "p"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unexpected profile: %v", err)
	}
}

func TestImportRuntimeConfirmationRequiresOwnerDecision(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	observed := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	if err := store.ImportRuntimeConfirmation(ctx, "b", "op", observed); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing decision: %v", err)
	}
	if err := store.ImportDecision(ctx, "b", "op", Decision{Status: DecisionAccepted, Profile: &observed}); err != nil {
		t.Fatal(err)
	}
	if err := store.ImportRuntimeConfirmation(ctx, "c", "op", observed); !errors.Is(err, profiles.ErrNotOwner) {
		t.Fatalf("wrong owner: %v", err)
	}
	mismatch := observed
	mismatch.Version = 2
	if err := store.ImportRuntimeConfirmation(ctx, "b", "op", mismatch); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatalf("mismatch: %v", err)
	}
	op, err := store.Get(ctx, "op")
	if err != nil || op.Status != Applying {
		t.Fatalf("premature confirmation: %+v %v", op, err)
	}
	if err := store.ImportRuntimeConfirmation(ctx, "b", "op", observed); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.ImportRuntimeConfirmation(ctx, "b", "op", observed); err != nil {
		t.Fatal(err)
	}
	op, err = store.Get(ctx, "op")
	if err != nil || op.Status != Applied {
		t.Fatalf("result: %+v %v", op, err)
	}
}

func TestImportRuntimeConfirmationCannotBypassLocalRuntimeJob(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	decision, err := store.Decide(ctx, "b", "op")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ImportRuntimeConfirmation(ctx, "b", "op", *decision.Profile); !errors.Is(err, ErrLocalRuntimeJob) {
		t.Fatalf("local job bypass: %v", err)
	}
	op, err := store.Get(ctx, "op")
	if err != nil || op.Status != Applying {
		t.Fatalf("operation: %+v %v", op, err)
	}
}

func TestImportRuntimeConfirmationRollback(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: profiles.Create}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	observed := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	if err := store.ImportDecision(ctx, "b", "op", Decision{Status: DecisionAccepted, Profile: &observed}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`CREATE TRIGGER reject_applied BEFORE UPDATE ON operations WHEN NEW.status = 'Applied' BEGIN SELECT RAISE(ABORT, 'simulated failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.ImportRuntimeConfirmation(ctx, "b", "op", observed); err == nil {
		t.Fatal("expected failure")
	}
	var count int
	if err := store.db.QueryRow("SELECT count(*) FROM remote_observations").Scan(&count); err != nil || count != 0 {
		t.Fatalf("observations=%d err=%v", count, err)
	}
	op, err := store.Get(ctx, "op")
	if err != nil || op.Status != Applying {
		t.Fatalf("operation=%+v err=%v", op, err)
	}
	if _, err := store.db.Exec("DROP TRIGGER reject_applied"); err != nil {
		t.Fatal(err)
	}
	if err := store.ImportRuntimeConfirmation(ctx, "b", "op", observed); err != nil {
		t.Fatal(err)
	}
}

func TestRevokeFromSnapshot(t *testing.T) {
	ctx := context.Background()
	for _, revoked := range []bool{false, true} {
		db, err := Open(filepath.Join(t.TempDir(), "replica.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		cmd := profiles.Command{OperationID: "remove", ProfileID: "p", OwnerID: "b", Kind: profiles.Revoke, ExpectedVersion: 1}
		if _, err = db.Accept(ctx, cmd); err != nil {
			t.Fatal(err)
		}
		before := profiles.Profile{ID: "p", OwnerID: "b", Version: 1, Protocol: "awg"}
		after := before
		after.Version++
		after.Revoked = true
		snap := before
		if revoked {
			snap = after
		}
		page := profiles.Snapshot{Owner: "b", Head: 2, Rows: []profiles.SnapshotRow{{Sequence: 2, Profile: snap}}}
		if err = db.ImportSnapshot(ctx, page, 1); err != nil {
			t.Fatal(err)
		}
		wrong := after
		wrong.Protocol = "other"
		if err = db.ImportDecision(ctx, "b", "remove", Decision{Status: DecisionAccepted, Profile: &wrong}); err == nil {
			t.Fatal("accepted protocol change")
		}
		if err = db.ImportDecision(ctx, "b", "remove", Decision{Status: DecisionAccepted, Profile: &after}); err != nil {
			t.Fatalf("snapshot revoked=%v: %v", revoked, err)
		}
		if got, e := db.Confirmed(ctx, "b", "p"); e != nil || got != snap {
			t.Fatal(got, e)
		}
		if _, e := db.RuntimeJob(ctx, "remove"); !errors.Is(e, ErrNotFound) {
			t.Fatal(e)
		}
	}
}

func TestLateDecisionAfterCompactedDeletion(t *testing.T) {
	ctx := context.Background()
	for _, withDesired := range []bool{false, true} {
		db, err := Open(filepath.Join(t.TempDir(), "r.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		v1 := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
		v2 := v1
		v2.Version = 2
		v2.Blocked = true
		v3 := v1
		v3.Version = 3
		v3.Revoked = true
		page := profiles.Snapshot{Owner: "b", Head: 3, Rows: []profiles.SnapshotRow{{Sequence: 3, Profile: v3}}}
		if err = db.ImportSnapshot(ctx, page, 1); err != nil {
			t.Fatal(err)
		}
		if withDesired {
			cmd := profiles.Command{OperationID: "delete", ProfileID: "p", OwnerID: "b", ExpectedVersion: 2, Kind: profiles.Revoke}
			if _, err = db.Accept(ctx, cmd); err != nil {
				t.Fatal(err)
			}
			if err = db.ImportDecision(ctx, "b", "delete", Decision{Status: DecisionAccepted, Profile: &v3}); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range []profiles.Profile{v2, v1} {
			cmd := profiles.Command{OperationID: "block", ProfileID: "p", OwnerID: "b", ExpectedVersion: 1, Kind: profiles.Block}
			if p.Version == 1 {
				cmd.OperationID = "create"
				cmd.Kind = profiles.Create
				cmd.Protocol = "awg"
				cmd.ExpectedVersion = 0
			}
			if _, err = db.Accept(ctx, cmd); err != nil {
				t.Fatal(err)
			}
			wrong := p
			wrong.Protocol = "other"
			if err = db.ImportDecision(ctx, "b", cmd.OperationID, Decision{Status: DecisionAccepted, Profile: &wrong}); !errors.Is(err, ErrDecisionMismatch) {
				t.Fatalf("invalid history: %v", err)
			}
			if err = db.ImportDecision(ctx, "b", cmd.OperationID, Decision{Status: DecisionAccepted, Profile: &p}); err != nil {
				t.Fatalf("late v%d: %v", p.Version, err)
			}
			if err = db.ImportRuntimeConfirmation(ctx, "b", cmd.OperationID, p); err != nil {
				t.Fatal(err)
			}
			if op, e := db.Get(ctx, cmd.OperationID); e != nil || op.Status != Applied {
				t.Fatal(op, e)
			}
			if got, e := db.Confirmed(ctx, "b", "p"); e != nil || got != v3 {
				t.Fatal(got, e)
			}
			got, e := db.Profile(ctx, "p")
			if withDesired && (e != nil || got != v3) || !withDesired && !errors.Is(e, ErrNotFound) {
				t.Fatalf("historical state written: %+v %v", got, e)
			}
		}
	}
}

func TestHistoryCannotReplaceRecordedVersionOrCrossRevocation(t *testing.T) {
	cmd := profiles.Command{OperationID: "other", ProfileID: "p", OwnerID: "b", Kind: profiles.Block, ExpectedVersion: 1}
	blocked := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 2, Blocked: true}
	if _, err := validateTransition(cmd, &blocked, nil, blocked); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatal(err)
	}
	tombstone := blocked
	tombstone.Blocked = false
	tombstone.Revoked = true
	if _, err := validateTransition(cmd, nil, &tombstone, blocked); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatal(err)
	}
	later := blocked
	later.Version = 4
	cmd.ExpectedVersion = 3
	if _, err := validateTransition(cmd, nil, &tombstone, later); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatal(err)
	}
	cmd.ExpectedVersion = 1
	cmd.Kind = profiles.Revoke
	if _, err := validateTransition(cmd, nil, &later, tombstone); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatal(err)
	}
}

func TestCompactedRotationSequence(t *testing.T) {
	p := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	var history []profiles.Profile
	var cmds []profiles.Command
	for _, kind := range []profiles.Kind{profiles.Rotate, profiles.Block, profiles.Unblock, profiles.Rotate, profiles.Revoke} {
		cmd := profiles.Command{OperationID: string(kind), OwnerID: "b", ProfileID: "p", Kind: kind, ExpectedVersion: p.Version}
		next, e := profiles.Decide("b", &p, cmd)
		if e != nil {
			t.Fatal(e)
		}
		history = append(history, next)
		cmds = append(cmds, cmd)
		p = next
	}
	for i, result := range history {
		if _, e := validateTransition(cmds[i], nil, &result, result); e != nil {
			t.Fatalf("same snapshot v%d: %v", result.Version, e)
		}
		historical, e := validateTransition(cmds[i], nil, &p, result)
		if e != nil || historical != (i < len(history)-1) {
			t.Fatalf("compacted v%d: %v", result.Version, e)
		}
	}
	rollback := p
	rollback.RotatedAt = 2
	if _, e := validateTransition(cmds[4], &history[3], nil, rollback); !errors.Is(e, ErrDecisionMismatch) {
		t.Fatal(e)
	}
}
