// Package mcp defines the versioned MCP scope vocabulary shared by Node
// token storage, the session token endpoints and the Streamable HTTP adapter.
// MCP remains a separate post-RC release feature and is feature-flagged in
// avari-node configuration.
package mcp

import (
	"errors"
	"fmt"
	"sort"

	"github.com/OstKost/avari-cluster/backend/internal/node/actions"
)

const (
	ScopeProfilesRead   = "profiles:read"
	ScopeProfilesWrite  = "profiles:write"
	ScopeProfilesExport = "profiles:export"
	ScopeServersRead    = "servers:read"
	ScopeRequestsRead   = "requests:read"
	ScopeRequestsDecide = "requests:decide"
	ScopeOperationsRead = "operations:read"
)

var (
	ErrInvalidRole   = errors.New("mcp role is not supported")
	ErrInvalidScopes = errors.New("invalid mcp scopes")
)

var allowedByRole = map[string]map[string]struct{}{
	"user": {
		ScopeProfilesRead:   {},
		ScopeProfilesWrite:  {},
		ScopeProfilesExport: {},
	},
	"admin": {
		ScopeServersRead:    {},
		ScopeRequestsRead:   {},
		ScopeRequestsDecide: {},
		ScopeOperationsRead: {},
	},
}

var knownScopes = map[string]struct{}{
	ScopeProfilesRead:   {},
	ScopeProfilesWrite:  {},
	ScopeProfilesExport: {},
	ScopeServersRead:    {},
	ScopeRequestsRead:   {},
	ScopeRequestsDecide: {},
	ScopeOperationsRead: {},
}

// KnownScope reports whether scope belongs to the v1 MCP scope vocabulary.
func KnownScope(scope string) bool {
	_, ok := knownScopes[scope]
	return ok
}

// AllowedScopes returns the sorted scopes a role may hold. Unknown roles get
// nil.
func AllowedScopes(role string) []string {
	set, ok := allowedByRole[actions.NormalizeRole(role)]
	if !ok {
		return nil
	}
	out := make([]string, 0, len(set))
	for scope := range set {
		out = append(out, scope)
	}
	sort.Strings(out)
	return out
}

// ValidateScopes checks a non-empty scope subset for a role. Unknown,
// duplicate and role-incompatible scopes are rejected. The returned slice is
// a sorted copy suitable for canonical storage.
func ValidateScopes(role string, scopes []string) ([]string, error) {
	set, ok := allowedByRole[actions.NormalizeRole(role)]
	if !ok {
		return nil, fmt.Errorf("%w: unknown role", ErrInvalidRole)
	}
	if len(scopes) == 0 {
		return nil, fmt.Errorf("%w: scopes required", ErrInvalidScopes)
	}
	seen := make(map[string]struct{}, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		if _, ok := knownScopes[scope]; !ok {
			return nil, fmt.Errorf("%w: unknown scope", ErrInvalidScopes)
		}
		if _, ok := seen[scope]; ok {
			return nil, fmt.Errorf("%w: duplicate scope", ErrInvalidScopes)
		}
		if _, ok := set[scope]; !ok {
			return nil, fmt.Errorf("%w: scope not allowed for role", ErrInvalidScopes)
		}
		seen[scope] = struct{}{}
		out = append(out, scope)
	}
	sort.Strings(out)
	return out, nil
}

// HasScope reports whether scopes contains the exact scope value.
func HasScope(scopes []string, scope string) bool {
	for _, value := range scopes {
		if value == scope {
			return true
		}
	}
	return false
}
