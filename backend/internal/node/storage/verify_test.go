package storage

import (
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

func TestMaintenanceSnapshot(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "owner.db")
	check := func(fail bool, want profiles.Profile) {
		t.Helper()
		got, err := MaintenanceSnapshot(ctx, path, "b")
		if fail {
			if err == nil {
				t.Fatal("unsafe snapshot")
			}
			return
		}
		if err != nil || len(got) != 1 || got[0] != want {
			t.Fatalf("snapshot: %v %v", got, err)
		}
	}
	check(true, profiles.Profile{})
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check(true, profiles.Profile{})
	for _, cmd := range []profiles.Command{
		{OperationID: "create", ProfileID: "p", OwnerID: "b", Kind: profiles.Create, Protocol: "awg"},
		{OperationID: "delete", ProfileID: "p", OwnerID: "b", Kind: profiles.Revoke, Protocol: "awg", ExpectedVersion: 1},
	} {
		if _, err := s.Accept(ctx, cmd); err != nil {
			t.Fatal(err)
		}
		check(true, profiles.Profile{})
		d, err := s.Decide(ctx, "b", cmd.OperationID)
		if err != nil || d.Profile == nil {
			t.Fatal(err)
		}
		check(true, profiles.Profile{})
		if err = s.ConfirmRuntime(ctx, cmd.OperationID, *d.Profile); err != nil {
			t.Fatal(err)
		}
		check(false, *d.Profile)
	}
	if _, err = s.db.Exec("DELETE FROM runtime_jobs WHERE operation_id='delete'"); err != nil {
		t.Fatal(err)
	}
	check(true, profiles.Profile{})
}
