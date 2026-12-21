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

func TestDecideBlockUnblockLifecycle(t *testing.T) {
	ctx := Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	block := Command{OperationID: "block", ProfileID: "p", OwnerID: "b", Kind: Block, ExpectedVersion: 1}
	blocked, err := Decide("b", &ctx, block)
	if err != nil || blocked.Version != 2 || !blocked.Blocked || blocked.Revoked || !blocked.ValidConfirmed() {
		t.Fatalf("block: %+v %v", blocked, err)
	}
	if _, err := Decide("b", &blocked, Command{OperationID: "block2", ProfileID: "p", OwnerID: "b", Kind: Block, ExpectedVersion: 2}); !errors.Is(err, ErrConflict) {
		t.Fatalf("double block: %v", err)
	}
	if _, err := Decide("b", &blocked, Command{OperationID: "rot", ProfileID: "p", OwnerID: "b", Kind: Rotate, ExpectedVersion: 2}); !errors.Is(err, ErrConflict) {
		t.Fatalf("rotate blocked: %v", err)
	}
	unblock := Command{OperationID: "unblock", ProfileID: "p", OwnerID: "b", Kind: Unblock, ExpectedVersion: 2}
	active, err := Decide("b", &blocked, unblock)
	if err != nil || active.Version != 3 || active.Blocked || !active.ValidConfirmed() {
		t.Fatalf("unblock: %+v %v", active, err)
	}
	if _, err := Decide("b", &active, Command{OperationID: "unblock2", ProfileID: "p", OwnerID: "b", Kind: Unblock, ExpectedVersion: 3}); !errors.Is(err, ErrConflict) {
		t.Fatalf("double unblock: %v", err)
	}
	revoked, err := Decide("b", &blocked, Command{OperationID: "revoke", ProfileID: "p", OwnerID: "b", Kind: Revoke, ExpectedVersion: 2})
	if err != nil || !revoked.Revoked || revoked.Version != 3 || !revoked.ValidConfirmed() {
		t.Fatalf("revoke blocked: %+v %v", revoked, err)
	}
}
