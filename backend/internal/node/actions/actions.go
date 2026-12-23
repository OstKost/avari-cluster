// Package actions is the single vocabulary of client command actions, the
// role -> action policy and the critical/self-service classification. Session
// commands, grants, trust verification and the HTTP layer must not maintain
// parallel copies of these tables.
package actions

import "sort"

// all is the canonical action set. Keep aliases (create/critical:create/...)
// here so every surface accepts the same values.
var all = map[string]struct{}{
	"create": {}, "revoke": {}, "block": {}, "unblock": {}, "rotate": {}, "export": {},
	"critical:create": {}, "critical:rotate": {}, "critical:export": {}, "critical:revoke": {},
	"profile:read": {}, "profile:update": {},
	"node:read": {}, "node:write": {}, "cascade:read": {}, "cascade:write": {},
	"user:read": {}, "user:write": {}, "request:read": {}, "request:decide": {},
	"membership:read": {}, "membership:write": {}, "trust:read": {}, "trust:checkpoint": {},
	"grant:read": {}, "grant:issue": {}, "grant:revoke": {}, "role:assign": {},
	"audit:read": {}, "operation:read": {},
	"billing:read": {}, "billing:adjust": {}, "billing:review": {}, "billing:configure": {}, "limit:read": {}, "limit:write": {},
	"self:profile:read": {}, "self:profile:create": {}, "self:profile:export": {},
	"self:balance:read": {}, "self:billing:pay": {}, "self:billing:snooze": {},
	"self:limit:read": {}, "self:request:create": {}, "self:request:read": {},
}

var userOnly = map[string]struct{}{
	"self:profile:read": {}, "self:profile:create": {}, "self:profile:export": {},
	"self:balance:read": {}, "self:billing:pay": {}, "self:billing:snooze": {},
	"self:limit:read": {}, "self:request:create": {}, "self:request:read": {},
}

var critical = map[string]struct{}{
	"critical:create": {}, "critical:rotate": {}, "critical:export": {}, "critical:revoke": {},
	"block": {}, "unblock": {}, "node:write": {}, "cascade:write": {}, "request:decide": {},
	"membership:write": {}, "trust:checkpoint": {}, "grant:issue": {}, "grant:revoke": {},
	"role:assign": {}, "billing:adjust": {}, "billing:review": {}, "billing:configure": {}, "limit:write": {},
}

// Valid reports whether action belongs to the canonical vocabulary.
func Valid(action string) bool {
	_, ok := all[action]
	return ok
}

// All returns the sorted canonical action list.
func All() []string {
	out := make([]string, 0, len(all))
	for action := range all {
		out = append(out, action)
	}
	sort.Strings(out)
	return out
}

// NormalizeRole maps legacy authority roles to the canonical session roles.
func NormalizeRole(role string) string {
	switch role {
	case "web-admin", "desktop-admin":
		return "admin"
	default:
		return role
	}
}

// ValidRole reports whether role is the admin or user session role. Legacy
// web-admin/desktop-admin roles remain accepted for stored grants and sessions.
func ValidRole(role string) bool {
	role = NormalizeRole(role)
	return role == "admin" || role == "user"
}

// UserOnly reports whether action is a self-service action unavailable to admin.
func UserOnly(action string) bool {
	_, ok := userOnly[action]
	return ok
}

// Critical reports whether action requires fresh trust, explicit UI
// confirmation and audit.
func Critical(action string) bool {
	_, ok := critical[action]
	return ok
}

// RoleAllows is the single role -> action policy. Legacy web-admin and
// desktop-admin grants/sessions are normalized to the admin role.
func RoleAllows(role, action string) bool {
	if !Valid(action) {
		return false
	}
	switch NormalizeRole(role) {
	case "admin":
		return !UserOnly(action)
	case "user":
		_, ok := userOnly[action]
		return ok
	default:
		return false
	}
}

// ProfileKind maps a profile action (including legacy critical/self aliases)
// to the canonical profiles.Kind string. Ok is false for non-profile actions.
func ProfileKind(action string) (kind string, self bool, ok bool) {
	switch action {
	case "create", "critical:create":
		return "create", false, true
	case "self:profile:create":
		return "create", true, true
	case "revoke", "critical:revoke":
		return "revoke", false, true
	case "rotate", "critical:rotate":
		return "rotate", false, true
	case "block":
		return "block", false, true
	case "unblock":
		return "unblock", false, true
	case "export", "critical:export", "self:profile:export":
		return "export", action == "self:profile:export", true
	}
	return "", false, false
}
