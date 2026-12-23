package mcp

import (
	"testing"
)

func TestValidateScopesNormalizesLegacyRoles(t *testing.T) {
	for _, role := range []string{"web-admin", "desktop-admin"} {
		got, err := ValidateScopes(role, []string{ScopeServersRead})
		if err != nil || len(got) != 1 || got[0] != ScopeServersRead {
			t.Fatalf("ValidateScopes(%q) = %v, %v", role, got, err)
		}
		if allowed := AllowedScopes(role); len(allowed) != 4 {
			t.Fatalf("AllowedScopes(%q) = %v", role, allowed)
		}
		if _, err := ValidateScopes(role, []string{ScopeProfilesRead}); err == nil {
			t.Fatalf("ValidateScopes(%q) accepted user scope", role)
		}
	}
	if got := AllowedScopes("unknown"); got != nil {
		t.Fatalf("AllowedScopes(unknown) = %v", got)
	}
}
