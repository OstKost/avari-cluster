// Package mcp implements the feature-flagged Streamable HTTP (JSON-RPC 2.0)
// adapter embedded in avari-node. It authenticates scoped bearer tokens issued
// by the session token routes and exposes read-only tools for users and
// administrators. It does not import SQL or the runtime Gate directly.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

var (
	ErrNotFound    = errors.New("mcp resource not found")
	ErrForbidden   = errors.New("mcp permission denied")
	ErrUnavailable = errors.New("mcp backend unavailable")
)

// OperationSummary is the safe operation projection returned by
// get_operation. It never contains envelopes, secrets or payloads with keys.
type OperationSummary struct {
	OperationID     string          `json:"operation_id"`
	Status          string          `json:"status"`
	ProfileID       string          `json:"profile_id,omitempty"`
	Kind            string          `json:"kind,omitempty"`
	ExpectedVersion uint64          `json:"expected_version,omitempty"`
	Result          json.RawMessage `json:"result,omitempty"`
}

// Backend is the read application facade used by MCP tools. The production
// implementation is NodeBackend wired in cmd/avari-node/main.go; tests may
// provide a fake.
type Backend interface {
	ListProfiles(ctx context.Context, actorID string) (map[string]any, error)
	GetProfile(ctx context.Context, actorID, profileID string) (storage.ProfileView, error)
	GetAvailability(ctx context.Context, actorID string) (map[string]any, error)
	GetLimits(ctx context.Context, actorID, role string) (map[string]any, error)
	GetOperation(ctx context.Context, actorID, role, operationID string) (OperationSummary, error)
	ListRequests(ctx context.Context) ([]httpapi.RegistrationRequestView, error)
	ListNodes(ctx context.Context) ([]httpapi.NodeView, error)
	CheckServers(ctx context.Context, actorID string) (map[string]any, error)
}

// NodeBackend is the Node read-model adapter for the MCP handler. It calls
// existing storage/admin/registry application methods and never touches SQL or
// runtime sockets directly.
type NodeBackend struct {
	Store    *storage.Store
	Admin    *admin.Store
	Auth     *httpapi.AuthService
	Registry interface {
		ListNodes(context.Context) ([]trust.NodeRecord, error)
	}
	Freshness *trust.Freshness
	ClientAPI *httpapi.ClientAPI
	NodeID    string
	ClusterID string
	Now       func() time.Time
}

func (b *NodeBackend) now() time.Time {
	if b != nil && b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func (b *NodeBackend) ListProfiles(ctx context.Context, actorID string) (map[string]any, error) {
	if b == nil || b.Store == nil {
		return nil, ErrUnavailable
	}
	views, err := b.Store.ListProfileViewsForUser(ctx, actorID)
	if err != nil {
		return nil, ErrUnavailable
	}
	if views == nil {
		views = []storage.ProfileView{}
	}
	return map[string]any{
		"owner_id":  b.NodeID,
		"stale":     false,
		"profiles":  views,
		"synced_at": b.now().UTC().Format(time.RFC3339),
	}, nil
}

func (b *NodeBackend) GetProfile(ctx context.Context, actorID, profileID string) (storage.ProfileView, error) {
	if b == nil || b.Store == nil {
		return storage.ProfileView{}, ErrUnavailable
	}
	view, err := b.Store.ProfileView(ctx, profileID)
	if errors.Is(err, storage.ErrNotFound) {
		// Pending self-service creates are not in the profiles table yet but
		// are visible through the same self profile projection.
		views, listErr := b.Store.ListProfileViewsForUser(ctx, actorID)
		if listErr != nil {
			return storage.ProfileView{}, ErrUnavailable
		}
		for _, candidate := range views {
			if candidate.ID == profileID {
				return candidate, nil
			}
		}
		return storage.ProfileView{}, ErrNotFound
	}
	if err != nil {
		return storage.ProfileView{}, ErrUnavailable
	}
	if view.UserID != actorID {
		// Foreign profiles are indistinguishable from missing ones.
		return storage.ProfileView{}, ErrNotFound
	}
	return view, nil
}

func (b *NodeBackend) GetAvailability(ctx context.Context, actorID string) (map[string]any, error) {
	if b == nil {
		return nil, ErrUnavailable
	}
	return httpapi.AvailabilityView(ctx, b.NodeID, b.Admin, b.now()), nil
}

func (b *NodeBackend) GetLimits(ctx context.Context, actorID, role string) (map[string]any, error) {
	if b == nil {
		return nil, ErrUnavailable
	}
	view, err := httpapi.SelfLimitsView(ctx, b.Admin, b.Store, actorID, role)
	if err != nil {
		return nil, ErrUnavailable
	}
	return view, nil
}

func safeAdminResult(result json.RawMessage) json.RawMessage {
	trimmed := strings.TrimSpace(string(result))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	return result
}

func (b *NodeBackend) GetOperation(ctx context.Context, actorID, role, operationID string) (OperationSummary, error) {
	if b == nil {
		return OperationSummary{}, ErrUnavailable
	}
	if role == "admin" {
		if b.Admin != nil {
			status, result, err := b.Admin.OperationResult(ctx, operationID)
			if err == nil {
				return OperationSummary{OperationID: operationID, Status: status, Result: safeAdminResult(result)}, nil
			}
			if !errors.Is(err, admin.ErrNotFound) {
				return OperationSummary{}, ErrUnavailable
			}
		}
		if b.Store == nil {
			return OperationSummary{}, ErrNotFound
		}
		op, err := b.Store.Get(ctx, operationID)
		if errors.Is(err, storage.ErrNotFound) {
			return OperationSummary{}, ErrNotFound
		}
		if err != nil {
			return OperationSummary{}, ErrUnavailable
		}
		return OperationSummary{
			OperationID: op.Command.OperationID, Status: string(op.Status),
			ProfileID: op.Command.ProfileID, Kind: string(op.Command.Kind),
			ExpectedVersion: op.Command.ExpectedVersion,
		}, nil
	}
	if b.Store == nil {
		return OperationSummary{}, ErrUnavailable
	}
	op, err := b.Store.Get(ctx, operationID)
	if errors.Is(err, storage.ErrNotFound) {
		return OperationSummary{}, ErrNotFound
	}
	if err != nil {
		return OperationSummary{}, ErrUnavailable
	}
	owned := op.Command.UserID != "" && op.Command.UserID == actorID
	if !owned && op.Command.ProfileID != "" {
		if userID, err := b.Store.ProfileUserID(ctx, op.Command.ProfileID); err == nil && userID != "" && userID == actorID {
			owned = true
		}
	}
	if !owned {
		return OperationSummary{}, ErrNotFound
	}
	return OperationSummary{
		OperationID: op.Command.OperationID, Status: string(op.Status),
		ProfileID: op.Command.ProfileID, Kind: string(op.Command.Kind),
		ExpectedVersion: op.Command.ExpectedVersion,
	}, nil
}

func (b *NodeBackend) ListRequests(ctx context.Context) ([]httpapi.RegistrationRequestView, error) {
	if b == nil || b.Auth == nil {
		return nil, ErrUnavailable
	}
	list, err := b.Auth.ListRequests(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}
	if list == nil {
		list = []httpapi.RegistrationRequestView{}
	}
	return list, nil
}

func (b *NodeBackend) ListNodes(ctx context.Context) ([]httpapi.NodeView, error) {
	if b == nil {
		return nil, ErrUnavailable
	}
	views, err := httpapi.ListNodesView(ctx, b.Registry, b.Admin, b.Store, b.NodeID)
	if err != nil {
		return nil, ErrUnavailable
	}
	if views == nil {
		views = []httpapi.NodeView{}
	}
	return views, nil
}

func safeCollectorError(value any) string {
	text, _ := value.(string)
	if text == "" {
		return ""
	}
	if strings.Contains(strings.ToLower(text), "not configured") {
		return "Collector is not configured"
	}
	return "collector unavailable"
}

func (b *NodeBackend) CheckServers(ctx context.Context, actorID string) (map[string]any, error) {
	if b == nil {
		return nil, ErrUnavailable
	}
	nodes, err := b.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	overview := map[string]any{
		"collector_available": false,
		"partial":             true,
		"stale":               true,
		"collector_error":     "Collector is not configured",
		"sources":             []any{},
		"zones":               []any{},
	}
	if b.ClientAPI != nil {
		overview = b.ClientAPI.MonitoringOverview(ctx)
	}
	monitoring := map[string]any{
		"collector_available": overview["collector_available"],
		"partial":             overview["partial"],
		"stale":               overview["stale"],
	}
	if message := safeCollectorError(overview["collector_error"]); message != "" {
		monitoring["collector_error"] = message
	}
	if sources, ok := overview["sources"]; ok && sources != nil {
		monitoring["sources"] = sources
	} else {
		monitoring["sources"] = []any{}
	}
	if zones, ok := overview["zones"]; ok && zones != nil {
		monitoring["zones"] = zones
	} else {
		monitoring["zones"] = []any{}
	}
	trustView := map[string]any{"fresh": false}
	if b.Freshness != nil && b.Freshness.RequireFresh(ctx) == nil {
		trustView["fresh"] = true
	}
	return map[string]any{
		"nodes":      nodes,
		"monitoring": monitoring,
		"trust":      trustView,
		"checked_at": b.now().UTC().Format(time.RFC3339),
	}, nil
}
