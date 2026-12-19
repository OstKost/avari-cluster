package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestLabRevokeAfterOwnerRecovery(t *testing.T) {
	var output bytes.Buffer
	if err := run(t.Context(), &output); err != nil {
		t.Fatal(err)
	}
	remaining := output.String()
	for _, stage := range []string{
		"demo-revoke: AcceptedLocally, revoked=false",
		"demo-revoke: Applying, revoked=false",
		"demo-revoke: Applied, revoked=true",
	} {
		_, after, found := strings.Cut(remaining, stage)
		if !found {
			t.Fatalf("missing or out-of-order stage %q in lab output:\n%s", stage, output.String())
		}
		remaining = after
	}
}
