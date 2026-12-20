package storage

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestImportRejectionBoundToSavedCommand(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "node.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cmd := profiles.Command{OwnerID: "b", OperationID: "op", ProfileID: "p", Kind: profiles.Create, Protocol: "awg"}
	envelope := []byte(`["grant","signature"]`)
	if _, err := db.AcceptSigned(ctx, cmd, envelope); err != nil {
		t.Fatal(err)
	}
	reject := func(c profiles.Command, e []byte) Decision {
		digest, err := profiles.RejectionDigest(c, e)
		if err != nil {
			t.Fatal(err)
		}
		return Decision{Status: profiles.DecisionRejected, RejectionDigest: digest}
	}
	correct := reject(cmd, envelope)
	wrong := reject(cmd, []byte(`["grant","other"]`))
	if equalDecisions(correct, wrong) {
		t.Fatal("different rejection digests compare equal")
	}
	other := cmd
	other.ProfileID = "q"
	for _, d := range []Decision{
		wrong, reject(other, envelope),
		{Status: profiles.DecisionRejected},
		{Status: profiles.DecisionRejected, RejectionDigest: correct.RejectionDigest, Profile: &profiles.Profile{}},
		{Status: DecisionConflict, RejectionDigest: correct.RejectionDigest},
	} {
		if err := db.ImportDecision(ctx, "b", "op", d); !errors.Is(err, ErrDecisionMismatch) {
			t.Fatalf("invalid decision: %v", err)
		}
	}
	if op, err := db.Get(ctx, "op"); err != nil || op.Status != AcceptedLocally {
		t.Fatal(op, err)
	}
	if err := db.ImportDecision(ctx, "b", "op", correct); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.ImportDecision(ctx, "b", "op", correct); err != nil {
		t.Fatal(err)
	}
	if err := db.ImportDecision(ctx, "b", "op", wrong); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatal(err)
	}
	events, err := db.Audit(ctx, "op", 0, 10)
	if err != nil || len(events) != 2 || events[1].Stage != "import-decision" || events[1].Outcome != "Rejected" {
		t.Fatal(events, err)
	}
	if op, err := db.Get(ctx, "op"); err != nil || op.Status != "Rejected" {
		t.Fatal(op, err)
	}
	if r, err := db.OwnerResult(ctx, "b", "op"); err != nil || !equalDecisions(r.Decision, correct) || r.Applied {
		t.Fatal(r, err)
	}
	if _, err := db.Profile(ctx, "p"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := db.RuntimeJob(ctx, "op"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if rows, err := db.ListAwaitingResults(ctx, "b", 0, 10); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	if _, err := db.db.Exec("UPDATE signed_commands SET envelope=? WHERE operation_id='op'", []byte(`["grant","other"]`)); err != nil {
		t.Fatal(err)
	}
	if err := db.ImportDecision(ctx, "b", "op", correct); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatalf("replay with corrupt envelope: %v", err)
	}
	if _, err := db.OwnerResult(ctx, "b", "op"); !errors.Is(err, ErrDecisionMismatch) {
		t.Fatalf("corrupt envelope exported: %v", err)
	}
}
