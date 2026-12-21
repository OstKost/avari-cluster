package session

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func validCommand() Command {
	return Command{
		V:               CommandVersion,
		Cluster:         "cluster-a",
		OperationID:     "op-1",
		ActorID:         "actor-1",
		GrantID:         "grant-1",
		Action:          "create",
		OwnerID:         "node-b",
		ProfileID:       "profile-1",
		ExpectedVersion: 0,
		PayloadSHA256:   strings.Repeat("a", 64),
	}
}

func TestCommandValidateAndDigest(t *testing.T) {
	cmd := validCommand()
	if err := cmd.Validate(); err != nil {
		t.Fatal(err)
	}
	raw, err := cmd.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(raw)
	got, err := cmd.Digest()
	if err != nil || got != want {
		t.Fatalf("digest mismatch: %x %x %v", got, want, err)
	}
	again, err := cmd.Canonical()
	if err != nil || string(again) != string(raw) {
		t.Fatal("canonical output is not deterministic")
	}
	// Changing only the payload hash must change the digest.
	cmd.PayloadSHA256 = strings.Repeat("b", 64)
	changed, err := cmd.Digest()
	if err != nil || changed == got {
		t.Fatal("digest did not change with payload")
	}
}

func TestCommandRejectsInvalidShape(t *testing.T) {
	cases := []func(*Command){
		func(c *Command) { c.V = "avari-command-v1" },
		func(c *Command) { c.Cluster = "" },
		func(c *Command) { c.OperationID = "bad id" },
		func(c *Command) { c.ActorID = "" },
		func(c *Command) { c.GrantID = "bad/id" },
		func(c *Command) { c.OwnerID = strings.Repeat("a", 129) },
		func(c *Command) { c.ProfileID = "" },
		func(c *Command) { c.Action = "delete" },
		func(c *Command) { c.PayloadSHA256 = "abc" },
		func(c *Command) { c.PayloadSHA256 = strings.Repeat("g", 64) },
		func(c *Command) { c.PayloadSHA256 = strings.Repeat("A", 64) },
	}
	for i, mutate := range cases {
		cmd := validCommand()
		mutate(&cmd)
		if err := cmd.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d accepted: %v", i, err)
		}
		if _, err := cmd.Digest(); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d digest accepted: %v", i, err)
		}
	}
}

func TestActionSetAndCritical(t *testing.T) {
	for _, action := range []string{"create", "critical:export", "self:profile:create", "billing:adjust"} {
		if !ValidAction(action) {
			t.Fatalf("missing action %q", action)
		}
	}
	if ValidAction("admin:*") || ValidAction("") {
		t.Fatal("unknown action accepted")
	}
	for _, action := range []string{"critical:create", "critical:rotate", "critical:export", "membership:write", "grant:issue", "role:assign", "cascade:write", "block", "unblock", "billing:adjust", "limit:write"} {
		if !IsCritical(action) {
			t.Fatalf("expected critical action %q", action)
		}
	}
	for _, action := range []string{"create", "self:profile:create", "profile:read"} {
		if IsCritical(action) {
			t.Fatalf("unexpected critical action %q", action)
		}
	}
	if _, err := hex.DecodeString(strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
}
