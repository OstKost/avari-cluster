package storage

import (
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestMaintenanceSnapshot(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "owner.db")
	check := func(fail bool, want *profiles.Profile) {
		t.Helper()
		got, err := MaintenanceSnapshot(ctx, path, "b")
		if fail {
			if err == nil {
				t.Fatal("unsafe snapshot")
			}
			return
		}
		if err != nil {
			t.Fatalf("snapshot failed: %v", err)
		}
		if want == nil {
			if len(got) != 0 {
				t.Fatalf("expected empty snapshot, got %v", got)
			}
			return
		}
		if len(got) != 1 || got[0] != *want {
			t.Fatalf("snapshot: %v", got)
		}
	}
	check(true, nil)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// A freshly opened empty database is a settled state (exit-only nodes have
	// no local owner profiles) and must verify with runtime ProfileCount=0.
	check(false, nil)
	for _, cmd := range []profiles.Command{
		{OperationID: "create", ProfileID: "p", OwnerID: "b", Kind: profiles.Create, Protocol: "awg"},
		{OperationID: "delete", ProfileID: "p", OwnerID: "b", Kind: profiles.Revoke, Protocol: "awg", ExpectedVersion: 1},
	} {
		if _, err := s.Accept(ctx, cmd); err != nil {
			t.Fatal(err)
		}
		check(true, nil)
		d, err := s.Decide(ctx, "b", cmd.OperationID)
		if err != nil || d.Profile == nil {
			t.Fatal(err)
		}
		check(true, nil)
		if err = s.ConfirmRuntime(ctx, cmd.OperationID, *d.Profile); err != nil {
			t.Fatal(err)
		}
		check(false, d.Profile)
	}
	if _, err = s.db.Exec("DELETE FROM runtime_jobs WHERE operation_id='delete'"); err != nil {
		t.Fatal(err)
	}
	check(true, nil)
}
