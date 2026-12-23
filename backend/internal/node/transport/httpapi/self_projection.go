package httpapi

import (
	"context"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

// AvailabilityView builds the safe self availability projection. It is shared
// by GET /api/v1/self/availability and the MCP get_availability tool.
func AvailabilityView(ctx context.Context, nodeID string, adminStore *admin.Store, now time.Time) map[string]any {
	now = now.UTC()
	nodeProtocols := []string{"awg", "hy2", "mieru"}
	if adminStore != nil {
		if metas, err := adminStore.ListNodeMetadata(ctx); err == nil {
			for _, meta := range metas {
				if meta.ID == nodeID && len(meta.Protocols) > 0 {
					nodeProtocols = meta.Protocols
					break
				}
			}
		}
	}
	return map[string]any{
		"checked_at": now.Format(time.RFC3339),
		"stale":      false,
		"servers": []map[string]any{{
			"id": nodeID, "name": nodeID, "role": "Owner", "status": "Available",
			"at": now.Format(time.RFC3339), "source": "Local", "protocols": nodeProtocols,
		}},
	}
}

// SelfLimitsView builds the safe self limits projection for an actor and role.
// It is shared by GET /api/v1/self/limits and the MCP get_limits tool.
func SelfLimitsView(ctx context.Context, adminStore *admin.Store, store *storage.Store, actorID, role string) (map[string]any, error) {
	limits := []map[string]any{}
	if adminStore != nil {
		list, err := adminStore.ListLimitsFor(ctx, actorID, role)
		if err != nil {
			return nil, err
		}
		used := 0
		if store != nil {
			if views, err := store.ListProfileViewsForUser(ctx, actorID); err == nil {
				for _, v := range views {
					if !v.Revoked && v.Status != "Revoked" {
						used++
					}
				}
			}
		}
		for _, item := range list {
			entry := map[string]any{
				"subject_type": item.SubjectType, "subject": item.Subject, "limit_key": item.LimitKey,
				"value": item.Value, "version": item.Version, "updated_at": item.UpdatedAt,
			}
			if item.Role != "" {
				entry["role"] = item.Role
			}
			if item.UserID != "" {
				entry["user_id"] = item.UserID
			}
			if item.LimitKey == "profiles" || item.LimitKey == "keys" {
				entry["used"] = used
			}
			limits = append(limits, entry)
		}
	}
	return map[string]any{"limits": limits, "stale": false}, nil
}
