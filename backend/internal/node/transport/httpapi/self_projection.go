package httpapi

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// NodeRegistry is the trust-registry read surface used by the safe
// availability projection and server-selection validation.
type NodeRegistry interface {
	ListNodes(context.Context) ([]trust.NodeRecord, error)
}

var (
	ErrUnknownServer     = errors.New("unknown server_id")
	ErrServerUnavailable = errors.New("server unavailable")
)

type availabilityServer struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Country           string   `json:"country,omitempty"`
	Role              string   `json:"role"`
	Access            string   `json:"access,omitempty"`
	Protocols         []string `json:"protocols"`
	Status            string   `json:"status"`
	At                string   `json:"at"`
	Source            string   `json:"source"`
	Reason            string   `json:"reason,omitempty"`
	SupportsDirect    bool     `json:"supports_direct"`
	SupportsDoubleHop bool     `json:"supports_double_hop"`
}

type catalogNode struct {
	id      string
	meta    admin.NodeMeta
	hasMeta bool
	reg     trust.NodeRecord
	hasReg  bool
	local   bool
}

// availabilityCatalog aggregates all cluster servers from the local node, the
// applied admin node metadata and the trust registry. Read failures degrade to
// a safe partial result with stale=true instead of failing the whole view.
func availabilityCatalog(ctx context.Context, nodeID string, adminStore *admin.Store, registry NodeRegistry, now time.Time) ([]availabilityServer, bool) {
	at := now.UTC().Format(time.RFC3339)
	stale := false
	entries := map[string]*catalogNode{}
	get := func(id string) *catalogNode {
		if e, ok := entries[id]; ok {
			return e
		}
		e := &catalogNode{id: id}
		entries[id] = e
		return e
	}
	if nodeID != "" {
		get(nodeID).local = true
	}
	if adminStore != nil {
		metas, err := adminStore.ListNodeMetadata(ctx)
		if err != nil {
			stale = true
		} else {
			for _, meta := range metas {
				if meta.ID == "" {
					continue
				}
				e := get(meta.ID)
				e.meta = meta
				e.hasMeta = true
			}
		}
	}
	if registry != nil {
		records, err := registry.ListNodes(ctx)
		if err != nil {
			stale = true
		} else {
			for _, rec := range records {
				id := rec.NodeID
				if id == "" {
					id = rec.Subject
				}
				if id == "" {
					continue
				}
				e := get(id)
				e.reg = rec
				e.hasReg = true
			}
		}
	}
	doubleHop := map[string]bool{}
	if adminStore != nil {
		if ids, err := adminStore.ListCascadeEndpointIDs(ctx); err != nil {
			stale = true
		} else {
			for _, id := range ids {
				if id != "" {
					doubleHop[id] = true
				}
			}
		}
	}
	ids := make([]string, 0, len(entries))
	for id := range entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	servers := make([]availabilityServer, 0, len(ids))
	for _, id := range ids {
		e := entries[id]
		server := availabilityServer{
			ID: id, Name: id, Role: "Node", Status: "Available", At: at,
			Source: "Registry", Protocols: []string{},
		}
		if e.hasMeta {
			meta := e.meta
			if meta.Name != "" {
				server.Name = meta.Name
			}
			server.Country = meta.Country
			if meta.Role != "" {
				server.Role = meta.Role
			}
			server.Access = meta.Access
			if len(meta.Protocols) > 0 {
				server.Protocols = append([]string(nil), meta.Protocols...)
			}
			server.Source = "Metadata"
		}
		if e.local {
			server.Source = "Local"
			if !e.hasMeta {
				server.Role = "Owner"
				server.Access = "admin"
			}
			if len(server.Protocols) == 0 {
				server.Protocols = []string{"awg", "hy2", "mieru"}
			}
		}
		if e.hasReg {
			rec := e.reg
			if rec.Status != "" && rec.Status != "Active" {
				server.Status = "Unavailable"
				if strings.EqualFold(rec.Status, "Revoked") {
					server.Reason = "membership revoked"
				} else {
					server.Reason = "server unavailable"
				}
			} else if !e.hasMeta && !e.local {
				server.Role = "Node"
				server.Access = "public"
				server.Source = "Registry"
			}
		}
		server.SupportsDirect = server.Status == "Available" && len(server.Protocols) > 0
		server.SupportsDoubleHop = server.Status == "Available" && doubleHop[id]
		servers = append(servers, server)
	}
	return servers, stale
}

// AvailabilityView builds the safe self availability projection. It is shared
// by GET /api/v1/self/availability and the MCP get_availability tool.
func AvailabilityView(ctx context.Context, nodeID string, adminStore *admin.Store, registry NodeRegistry, now time.Time) map[string]any {
	now = now.UTC()
	servers, stale := availabilityCatalog(ctx, nodeID, adminStore, registry, now)
	return map[string]any{
		"checked_at": now.Format(time.RFC3339),
		"stale":      stale,
		"servers":    servers,
	}
}

// ValidateServerSelection rejects unknown or unavailable cluster servers using
// the same aggregated catalog as the availability projection. An empty
// server_id remains valid for backward compatibility.
func ValidateServerSelection(ctx context.Context, nodeID string, adminStore *admin.Store, registry NodeRegistry, serverID string, now time.Time) error {
	if serverID == "" {
		return nil
	}
	servers, _ := availabilityCatalog(ctx, nodeID, adminStore, registry, now)
	for _, server := range servers {
		if server.ID != serverID {
			continue
		}
		if server.Status != "Available" {
			return ErrServerUnavailable
		}
		return nil
	}
	return ErrUnknownServer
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
