package opstore

import (
	"errors"
	"testing"
)

func TestReplaySameRequest(t *testing.T) {
	digest := Digest("payment_submit", "actor", "100", "note")
	existing := Entry{OperationID: "op1", Kind: "payment_submit", ActorID: "actor", Digest: digest}
	found, err := Replay(existing, "payment_submit", "actor", digest)
	if !found || err != nil {
		t.Fatalf("identical retry rejected: found=%v err=%v", found, err)
	}
	if found, err := Replay(Entry{}, "payment_submit", "actor", digest); found || err != nil {
		t.Fatalf("new operation not distinguishable: found=%v err=%v", found, err)
	}
}

func TestReplayDetectsDifferentRequest(t *testing.T) {
	digest := Digest("kind", "a")
	cases := []Entry{
		{OperationID: "op", Kind: "other", ActorID: "a", Digest: digest},
		{OperationID: "op", Kind: "kind", ActorID: "b", Digest: digest},
		{OperationID: "op", Kind: "kind", ActorID: "a", Digest: Digest("kind", "b")},
	}
	for _, existing := range cases {
		if _, err := Replay(existing, "kind", "a", digest); !errors.Is(err, ErrConflict) {
			t.Fatalf("mismatched retry accepted: %+v -> %v", existing, err)
		}
	}
}

func TestStatusAndDigest(t *testing.T) {
	for _, s := range []Status{AcceptedLocally, Applying, Applied, Conflict} {
		if !s.Valid() {
			t.Fatalf("canonical status %q rejected", s)
		}
	}
	if Status("Pending").Valid() {
		t.Fatal("unknown status accepted")
	}
	if Digest("kind", "a") == Digest("kind", "b") || Digest("kind", "a") != Digest("kind", "a") {
		t.Fatal("digest is not deterministic and request-bound")
	}
}
