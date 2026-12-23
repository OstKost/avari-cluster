package trust

import (
	"sort"

	"github.com/OstKost/avari-cluster/backend/internal/node/actions"
)

// RoleAllows is the single role -> action policy used by session reads and
// commands. Authority-selected sessions carry only a role; per-action signed
// grants are no longer required for ordinary work.
func RoleAllows(role, action string) bool {
	return GrantRoleAllows(role, action)
}

// PermissionsForRole returns the sorted action list for a role. Clients use it
// as display/UX hints only; the server always re-checks the role on each call.
func PermissionsForRole(role string) []string {
	all := actions.All()
	out := make([]string, 0, len(all))
	for _, action := range all {
		if RoleAllows(role, action) {
			out = append(out, action)
		}
	}
	sort.Strings(out)
	return out
}

func validSessionRole(role string) bool { return actions.ValidRole(role) }
