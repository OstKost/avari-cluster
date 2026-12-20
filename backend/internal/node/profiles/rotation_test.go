package profiles

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProfileRotatedAtJSON(t *testing.T) {
	initial := Profile{ID: "profile-1", OwnerID: "node-b", Protocol: "awg", Version: 1}
	data, err := json.Marshal(initial)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"ID":"profile-1","OwnerID":"node-b","Protocol":"awg","Version":1,"Revoked":false}`
	if string(data) != want {
		t.Fatalf("zero RotatedAt changed v1 JSON: got %s, want %s", data, want)
	}
	if strings.Contains(string(data), "RotatedAt") {
		t.Fatalf("zero RotatedAt must be omitted from JSON: %s", data)
	}

	var decoded Profile
	if err := json.Unmarshal([]byte(want), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.RotatedAt != 0 {
		t.Fatalf("legacy JSON must decode RotatedAt as initial key, got %d", decoded.RotatedAt)
	}

	rotated := initial
	rotated.RotatedAt = 2
	data, err = json.Marshal(rotated)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["RotatedAt"] != float64(2) {
		t.Fatalf("nonzero RotatedAt missing from JSON: %s", data)
	}
}

func TestProfileValidRotation(t *testing.T) {
	tests := []struct {
		name    string
		profile Profile
		want    bool
	}{
		{name: "zero is initial key", profile: Profile{Version: 1}, want: true},
		{name: "initial key can be revoked", profile: Profile{Version: 2, Revoked: true}, want: true},
		{name: "rotation at current version", profile: Profile{Version: 2, RotatedAt: 2}, want: true},
		{name: "rotation before current version", profile: Profile{Version: 3, RotatedAt: 2}, want: true},
		{name: "rotation before revocation", profile: Profile{Version: 3, Revoked: true, RotatedAt: 2}, want: true},
		{name: "rotation version one rejected", profile: Profile{Version: 1, RotatedAt: 1}, want: false},
		{name: "rotation version below minimum rejected", profile: Profile{Version: 3, RotatedAt: 1}, want: false},
		{name: "rotation ahead of profile version", profile: Profile{Version: 1, RotatedAt: 2}, want: false},
		{name: "rotation ahead of revoked version", profile: Profile{Version: 2, Revoked: true, RotatedAt: 3}, want: false},
		{name: "rotation same version as revocation", profile: Profile{Version: 2, Revoked: true, RotatedAt: 2}, want: false},
		{name: "later rotation same version as revocation", profile: Profile{Version: 4, Revoked: true, RotatedAt: 4}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.profile.ValidRotation(); got != tt.want {
				t.Fatalf("ValidRotation() = %v, want %v for %+v", got, tt.want, tt.profile)
			}
		})
	}
}

func TestProfileRotationFollows(t *testing.T) {
	tests := []struct {
		name string
		old  Profile
		next Profile
		want bool
	}{
		{
			name: "initial key unchanged",
			old:  Profile{Version: 1},
			next: Profile{Version: 1},
			want: true,
		},
		{
			name: "initial key carried to later version",
			old:  Profile{Version: 1},
			next: Profile{Version: 2, Revoked: true},
			want: true,
		},
		{
			name: "initial key rotates in next version",
			old:  Profile{Version: 1},
			next: Profile{Version: 2, RotatedAt: 2},
			want: true,
		},
		{
			name: "rotation carried to later version",
			old:  Profile{Version: 3, RotatedAt: 2},
			next: Profile{Version: 4, RotatedAt: 2},
			want: true,
		},
		{
			name: "rotation carried through revocation",
			old:  Profile{Version: 4, RotatedAt: 2},
			next: Profile{Version: 5, Revoked: true, RotatedAt: 2},
			want: true,
		},
		{
			name: "second rotation advances",
			old:  Profile{Version: 2, RotatedAt: 2},
			next: Profile{Version: 4, RotatedAt: 4},
			want: true,
		},
		{
			name: "rotation advances beyond observed version",
			old:  Profile{Version: 4, RotatedAt: 2},
			next: Profile{Version: 5, RotatedAt: 5},
			want: true,
		},
		{
			name: "cannot roll back to initial key",
			old:  Profile{Version: 3, RotatedAt: 2},
			next: Profile{Version: 4},
			want: false,
		},
		{
			name: "cannot roll back to earlier rotation",
			old:  Profile{Version: 4, RotatedAt: 3},
			next: Profile{Version: 5, RotatedAt: 2},
			want: false,
		},
		{
			name: "cannot drop rotation on same version",
			old:  Profile{Version: 3, RotatedAt: 2},
			next: Profile{Version: 3},
			want: false,
		},
		{
			name: "cannot introduce rotation at observed version",
			old:  Profile{Version: 2},
			next: Profile{Version: 2, RotatedAt: 2},
			want: false,
		},
		{
			name: "cannot introduce rotation before observed version",
			old:  Profile{Version: 3},
			next: Profile{Version: 4, RotatedAt: 2},
			want: false,
		},
		{
			name: "cannot introduce rotation equal to observed version",
			old:  Profile{Version: 3},
			next: Profile{Version: 4, RotatedAt: 3},
			want: false,
		},
		{
			name: "cannot introduce rotation into already observed version after earlier rotation",
			old:  Profile{Version: 4, RotatedAt: 2},
			next: Profile{Version: 5, RotatedAt: 3},
			want: false,
		},
		{
			name: "cannot roll back profile version",
			old:  Profile{Version: 3},
			next: Profile{Version: 2},
			want: false,
		},
		{
			name: "cannot roll back profile version with same rotation",
			old:  Profile{Version: 4, RotatedAt: 2},
			next: Profile{Version: 3, RotatedAt: 2},
			want: false,
		},
		{
			name: "rotation cannot be introduced at revocation version",
			old:  Profile{Version: 1},
			next: Profile{Version: 3, Revoked: true, RotatedAt: 3},
			want: false,
		},
		{
			name: "invalid old rotation rejected",
			old:  Profile{Version: 3, RotatedAt: 1},
			next: Profile{Version: 4, RotatedAt: 4},
			want: false,
		},
		{
			name: "invalid new rotation rejected",
			old:  Profile{Version: 1},
			next: Profile{Version: 2, RotatedAt: 1},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.next.RotationFollows(tt.old); got != tt.want {
				t.Fatalf("RotationFollows(%+v) = %v, want %v for %+v", tt.old, got, tt.want, tt.next)
			}
		})
	}
}

func TestDecideRotationLifecycle(t *testing.T) {
	p := Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
	cmd := Command{OperationID: "rotate", ProfileID: p.ID, OwnerID: p.OwnerID, Kind: Rotate, ExpectedVersion: 1}
	next, err := Decide("b", &p, cmd)
	if err != nil || next.Version != 2 || next.RotatedAt != 2 || next.Revoked {
		t.Fatalf("rotation: %+v %v", next, err)
	}
	if _, err = Decide("b", &next, cmd); err != ErrConflict {
		t.Fatal("stale rotation", err)
	}
	cmd.Kind, cmd.ExpectedVersion, cmd.OperationID = Revoke, 2, "revoke"
	last, err := Decide("b", &next, cmd)
	if err != nil || last.Version != 3 || last.RotatedAt != 2 || !last.Revoked {
		t.Fatalf("revoke: %+v %v", last, err)
	}
	cmd.Kind, cmd.ExpectedVersion, cmd.OperationID = Rotate, 3, "again"
	if _, err = Decide("b", &last, cmd); err != ErrConflict {
		t.Fatal("rotation after revoke", err)
	}
}
