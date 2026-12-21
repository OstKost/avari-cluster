package trust

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"
)

// RegistrationBaselineActions is the minimal self-service grant set issued
// automatically when a self-registered user is approved in Web Admin.
// Self-registration always creates a role "user" account.
var RegistrationBaselineActions = []string{
	"self:profile:read",
	"self:profile:create",
	"self:profile:export",
	"self:limit:read",
	// v7 billing baseline: an approved self-registered user can view their
	// dues status, submit a pending payment confirmation and snooze a reminder.
	"self:balance:read",
	"self:billing:pay",
	"self:billing:snooze",
}

// RegistrationGrantID returns the deterministic grant ID for a baseline
// registration grant. Retries of approval are idempotent.
func RegistrationGrantID(actorID, action string) string {
	sum := sha256.Sum256([]byte(actorID + "\x00" + action))
	return "reg-" + hex.EncodeToString(sum[:16])
}

// IssueRegistrationBaselineGrants signs and applies the baseline user grants
// for an approved self-registered account. Existing grants for the same actor
// and action are left untouched (including revoked ones).
func IssueRegistrationBaselineGrants(ctx context.Context, reg *SignedRegistry, key ed25519.PrivateKey, cluster, actorID string, now time.Time, ttl time.Duration) error {
	if reg == nil || len(key) != ed25519.PrivateKeySize || cluster == "" || len(cluster) > 128 || actorID == "" || len(actorID) > 128 || now.IsZero() || ttl < time.Second || ttl%time.Second != 0 {
		return ErrUnauthorized
	}
	existing, err := reg.ListGrantV3(ctx, actorID, "")
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(existing))
	for _, grant := range existing {
		seen[grant.Action] = true
	}
	notBefore := now.Unix()
	notAfter := now.Add(ttl).Unix()
	if notBefore <= 0 || notAfter <= notBefore {
		return ErrUnauthorized
	}
	for _, action := range RegistrationBaselineActions {
		if seen[action] {
			continue
		}
		grantID := RegistrationGrantID(actorID, action)
		token, err := SignGrantV3(key, GrantV3{
			Typ: GrantV3Type, Cluster: cluster, GrantID: grantID,
			ActorID: actorID, OwnerID: "*", ProfileID: "*", Action: action,
			Role: "user", NotBefore: notBefore, NotAfter: notAfter,
		})
		if err != nil {
			return err
		}
		event, err := SignGrantEvent(key, cluster, grantID, 1, "issue", token)
		if err != nil {
			return err
		}
		if err := reg.ApplyGrantEvent(ctx, event); err != nil {
			return err
		}
	}
	if len(RegistrationBaselineActions) == 0 {
		return errors.New("empty registration baseline")
	}
	return nil
}
