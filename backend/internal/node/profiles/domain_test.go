package profiles

import (
	"errors"
	"testing"
)

func TestDecideCreateAndUpdate(t *testing.T) {
	cmd := Command{OperationID: "op-1", ProfileID: "profile-1", OwnerID: "node-b", Protocol: "awg", Kind: Create}
	created, err := Decide("node-b", nil, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if created.Version != 1 || created.OwnerID != "node-b" || created.Protocol != "awg" || created.Revoked {
		t.Fatalf("unexpected created profile: %+v", created)
	}
	cmd.OperationID = "op-2"
	cmd.Kind = Revoke
	cmd.ExpectedVersion = 1
	revoked, err := Decide("node-b", &created, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if revoked.Version != 2 || !revoked.Revoked {
		t.Fatalf("unexpected revoked profile: %+v", revoked)
	}
	if created.Version != 1 || created.Revoked {
		t.Fatalf("original profile was mutated: %+v", created)
	}
}

func TestDecideRejectsForeignOwnerAndVersionConflicts(t *testing.T) {
	current := Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 2}
	cmd := Command{OperationID: "op", ProfileID: "p", OwnerID: "b", ExpectedVersion: 1, Kind: Revoke}
	if _, err := Decide("a", &current, cmd); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("expected owner error, got %v", err)
	}
	if _, err := Decide("b", &current, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected version conflict, got %v", err)
	}
}

func TestDecideDoesNotResurrectRevokedProfiles(t *testing.T) {
	current := Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 2, Revoked: true}
	cmd := Command{OperationID: "op", ProfileID: "p", OwnerID: "b", ExpectedVersion: 0, Protocol: "awg", Kind: Create}
	if _, err := Decide("b", &current, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict for existing tombstone, got %v", err)
	}
}

func TestDecideRejectsInvalidCommands(t *testing.T) {
	tests := []Command{
		{ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: Create},
		{OperationID: "op", OwnerID: "b", Protocol: "awg", Kind: Create},
		{OperationID: "op", ProfileID: "p", OwnerID: "b", Kind: Create},
		{OperationID: "op", ProfileID: "p", OwnerID: "b", Protocol: "awg", Kind: Create, ExpectedVersion: 1},
		{OperationID: "op", ProfileID: "p", OwnerID: "b", Kind: "unknown"},
	}
	for _, cmd := range tests {
		if _, err := Decide("b", nil, cmd); err == nil {
			t.Fatalf("expected invalid command to fail: %+v", cmd)
		}
	}
}

func TestDecideRejectsMismatchedProfileIdentity(t *testing.T) {
	current := Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	cmd := Command{OperationID: "op", ProfileID: "other", OwnerID: "b", ExpectedVersion: 1, Kind: Revoke}
	if _, err := Decide("b", &current, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected identity conflict, got %v", err)
	}
	cmd.ProfileID = "p"
	cmd.OwnerID = "c"
	if _, err := Decide("c", &current, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected owner conflict, got %v", err)
	}
}

func TestDecideRejectsVersionOverflow(t *testing.T) {
	current := Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: ^uint64(0)}
	cmd := Command{OperationID: "op", ProfileID: "p", OwnerID: "b", ExpectedVersion: current.Version, Kind: Revoke}
	if _, err := Decide("b", &current, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected overflow conflict, got %v", err)
	}
}

func TestBlockRequiresExplicitLaterUnblock(t *testing.T) {
	active := Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	apply := func(p Profile, k Kind, version uint64, conflict bool) Profile {
		t.Helper()
		next, err := Decide("b", &p, Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Kind: k, ExpectedVersion: version})
		if conflict && !errors.Is(err, ErrConflict) || !conflict && err != nil {
			t.Fatalf("%s on %+v: %v", k, p, err)
		}
		return next
	}
	apply(active, Unblock, 1, true)
	blocked := apply(active, Block, 1, false)
	if !blocked.Blocked || blocked.Version != 2 {
		t.Fatal(blocked)
	}
	apply(blocked, Unblock, 1, true)
	apply(blocked, Block, 2, true)
	restored := apply(blocked, Unblock, 2, false)
	if restored.Blocked || restored.Version != 3 || restored.Revoked {
		t.Fatal(restored)
	}
	revoked := apply(blocked, Revoke, 2, false)
	if !revoked.Revoked || revoked.Blocked {
		t.Fatal(revoked)
	}
	apply(revoked, Unblock, 3, true)
	apply(revoked, Block, 3, true)
}

func TestRotatePreservesAccessRestrictions(t *testing.T) {
	cmd := Command{OperationID: "r", ProfileID: "p", OwnerID: "b", ExpectedVersion: 2, Kind: Rotate}
	for _, p := range []Profile{
		{ID: "p", OwnerID: "b", Protocol: "awg", Version: 2, Blocked: true},
		{ID: "p", OwnerID: "b", Protocol: "awg", Version: 2, Revoked: true},
		{ID: "p", OwnerID: "b", Protocol: "awg", Version: 3, RotatedAt: 3},
	} {
		if _, err := Decide("b", &p, cmd); !errors.Is(err, ErrConflict) {
			t.Fatal(p, err)
		}
	}
}
