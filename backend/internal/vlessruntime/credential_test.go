package vlessruntime

import (
	"github.com/google/uuid"
	"testing"
)

func TestFreshCredentialPerIssue(t *testing.T) {
	a, err := newCredential()
	if err != nil {
		t.Fatal(err)
	}
	b, err := newCredential()
	if err != nil || a == b {
		t.Fatal("failed to rotate credential")
	}
	for _, s := range []string{a, b} {
		id, err := uuid.Parse(s)
		if err != nil || id.Version() != 4 || id.Variant() != uuid.RFC4122 || s != id.String() {
			t.Fatal("expected canonical UUIDv4")
		}
	}
}
