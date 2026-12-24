// Package mcp implements the feature-flagged Streamable HTTP (JSON-RPC 2.0)
// adapter embedded in avari-node. It authenticates scoped bearer tokens issued
// by the session token routes and exposes read-only tools for users and
// administrators. It does not import SQL or the runtime Gate directly.
package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/protocols"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

var (
	ErrNotFound    = errors.New("mcp resource not found")
	ErrForbidden   = errors.New("mcp permission denied")
	ErrUnavailable = errors.New("mcp backend unavailable")
	ErrConflict    = errors.New("mcp conflict")
	ErrInvalid     = errors.New("mcp invalid request")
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

// Backend is the application facade used by MCP tools. The production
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
	PrepareCreateProfile(ctx context.Context, p Principal, input PrepareCreateProfileInput) (PendingActionView, error)
	PrepareExportProfile(ctx context.Context, p Principal, profileID, operationID string) (PendingActionView, error)
	PrepareApproveRequest(ctx context.Context, p Principal, requestID, operationID string) (PendingActionView, error)
	PrepareRejectRequest(ctx context.Context, p Principal, requestID, reason, operationID string) (PendingActionView, error)
}

// PrepareCreateProfileInput is the validated argument set for
// prepare_create_profile. It never contains credentials or secrets.
type PrepareCreateProfileInput struct {
	OperationID string
	Name        string
	Protocol    string
	Route       string
	ServerID    string
	ProfileID   string
}

// PendingActionView is the safe result of a prepare_* tool. It contains no
// tokens, hashes or raw domain payloads.
type PendingActionView struct {
	ActionID    string `json:"action_id"`
	OperationID string `json:"operation_id"`
	Status      string `json:"status"`
	Tool        string `json:"tool"`
	Summary     string `json:"summary"`
	ExpiresAt   string `json:"expires_at"`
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
	return httpapi.AvailabilityView(ctx, b.NodeID, b.Admin, b.Registry, b.now()), nil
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

func mcpNowTime(b *NodeBackend) time.Time {
	if b != nil && b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func newMCPOperationID() string {
	return "mcp-op-" + strings.ToLower(rand.Text())
}

func mcpParamsDigest(params []byte) string {
	sum := sha256.Sum256(params)
	return hex.EncodeToString(sum[:])
}

func deterministicProfileID(operationID string) string {
	sum := sha256.Sum256([]byte(operationID))
	return "p-mcp-" + hex.EncodeToString(sum[:8])
}

func validHumanText(value string, max int) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > max {
		return "", false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	return value, true
}

func sanitizeMCPText(value string, max int) string {
	value = strings.TrimSpace(value)
	var out strings.Builder
	count := 0
	for _, r := range value {
		if count >= max {
			break
		}
		if r < 0x20 || r == 0x7f {
			r = ' '
		}
		out.WriteRune(r)
		count++
	}
	return strings.TrimSpace(out.String())
}

func mapMCPPendingError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, accounts.ErrMCPActionConflict):
		return ErrConflict
	case errors.Is(err, accounts.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, accounts.ErrInvalid):
		return ErrInvalid
	default:
		return ErrUnavailable
	}
}

func pendingActionView(action accounts.MCPPendingAction) PendingActionView {
	return PendingActionView{
		ActionID: action.ID, OperationID: action.OperationID, Status: action.Status,
		Tool: action.Tool, Summary: action.Summary,
		ExpiresAt: time.Unix(action.ExpiresAt, 0).UTC().Format(time.RFC3339),
	}
}

type mcpCreateProfileParams struct {
	OperationID string `json:"operation_id"`
	Tool        string `json:"tool"`
	ProfileID   string `json:"profile_id"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"`
	Route       string `json:"route"`
	ServerID    string `json:"server_id,omitempty"`
}

// PrepareCreateProfile validates the profile creation intent and stores a
// pending action. It does not create or mutate domain state; execution happens
// only after Telegram confirmation.
func (b *NodeBackend) PrepareCreateProfile(ctx context.Context, p Principal, input PrepareCreateProfileInput) (PendingActionView, error) {
	if b == nil || b.Auth == nil || b.Auth.Accounts == nil || b.Store == nil || b.NodeID == "" {
		return PendingActionView{}, ErrUnavailable
	}
	if p.Role != "user" || !mcpaccess.HasScope(p.Scopes, mcpaccess.ScopeProfilesWrite) ||
		!trust.RoleAllows(p.Role, "self:profile:create") || p.TokenID == "" {
		return PendingActionView{}, ErrForbidden
	}
	operationID := strings.TrimSpace(input.OperationID)
	if operationID == "" {
		operationID = newMCPOperationID()
	} else if !validID(operationID) {
		return PendingActionView{}, ErrInvalid
	}
	name, ok := validHumanText(input.Name, 128)
	if !ok {
		return PendingActionView{}, ErrInvalid
	}
	canonical, ok := protocols.Canonical(input.Protocol)
	if !ok || canonical != input.Protocol || canonical == "" {
		return PendingActionView{}, ErrInvalid
	}
	if input.Route != "Direct" && input.Route != "Double Hop" {
		return PendingActionView{}, ErrInvalid
	}
	if input.ServerID != "" && !validID(input.ServerID) {
		return PendingActionView{}, ErrInvalid
	}
	if input.ServerID != "" {
		if err := httpapi.ValidateServerSelection(ctx, b.NodeID, b.Admin, b.Registry, input.ServerID, mcpNowTime(b)); err != nil {
			return PendingActionView{}, ErrInvalid
		}
	}
	profileID := strings.TrimSpace(input.ProfileID)
	if profileID == "" {
		// Deterministic per operation so retries with the same operation_id
		// produce the same canonical parameters and digest.
		profileID = deterministicProfileID(operationID)
	} else if !validID(profileID) {
		return PendingActionView{}, ErrInvalid
	}
	payload, err := json.Marshal(commands.ProfilePayload{
		Protocol: canonical, Name: name, Route: input.Route,
		OwnerID: b.NodeID, ProfileID: profileID, ServerID: input.ServerID,
	})
	if err != nil {
		return PendingActionView{}, ErrUnavailable
	}
	base := profiles.Command{OperationID: operationID, ProfileID: profileID, OwnerID: b.NodeID, ExpectedVersion: 0}
	cmd, err := commands.BuildProfileCommand("self:profile:create", payload, base, p.ActorID)
	if err != nil || cmd.Validate() != nil {
		return PendingActionView{}, ErrInvalid
	}
	params := mcpCreateProfileParams{
		OperationID: operationID, Tool: "prepare_create_profile", ProfileID: profileID,
		Name: name, Protocol: canonical, Route: input.Route, ServerID: input.ServerID,
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		return PendingActionView{}, ErrUnavailable
	}
	summary := sanitizeMCPText(fmt.Sprintf("Создать профиль «%s» (%s, %s)", name, canonical, input.Route), 512)
	action, err := b.Auth.Accounts.CreateMCPPendingAction(ctx, accounts.CreateMCPPendingActionInput{
		ActorID: p.ActorID, TokenID: p.TokenID, OperationID: operationID,
		Tool: "prepare_create_profile", TargetID: profileID,
		Params: encoded, ParamsDigest: mcpParamsDigest(encoded), Summary: summary,
		TTL: accounts.MCPPendingActionTTL, Now: mcpNowTime(b),
	})
	if err != nil {
		return PendingActionView{}, mapMCPPendingError(err)
	}
	return pendingActionView(action), nil
}

func (b *NodeBackend) prepareRequestDecision(ctx context.Context, p Principal, requestID, reason, operationID, decision string) (PendingActionView, error) {
	if b == nil || b.Auth == nil || b.Auth.Accounts == nil {
		return PendingActionView{}, ErrUnavailable
	}
	if p.Role != "admin" || !mcpaccess.HasScope(p.Scopes, mcpaccess.ScopeRequestsDecide) ||
		!trust.RoleAllows(p.Role, "request:decide") || p.TokenID == "" {
		return PendingActionView{}, ErrForbidden
	}
	operationID = strings.TrimSpace(operationID)
	if operationID == "" {
		operationID = newMCPOperationID()
	} else if !validID(operationID) {
		return PendingActionView{}, ErrInvalid
	}
	requestID = strings.TrimSpace(requestID)
	if !validID(requestID) {
		return PendingActionView{}, ErrInvalid
	}
	if decision != "approve" && decision != "reject" {
		return PendingActionView{}, ErrInvalid
	}
	reason = strings.TrimSpace(reason)
	if decision == "reject" {
		if _, ok := validHumanText(reason, 512); !ok {
			return PendingActionView{}, ErrInvalid
		}
	} else {
		reason = ""
	}
	list, err := b.Auth.ListRequests(ctx)
	if err != nil {
		return PendingActionView{}, ErrUnavailable
	}
	var target *httpapi.RegistrationRequestView
	for i := range list {
		if list[i].ID == requestID {
			target = &list[i]
			break
		}
	}
	if target == nil {
		return PendingActionView{}, ErrNotFound
	}
	if target.Status != "New" {
		return PendingActionView{}, ErrConflict
	}
	tool := "prepare_approve_request"
	if decision == "reject" {
		tool = "prepare_reject_request"
	}
	params := mcpRequestDecisionParams{
		OperationID: operationID, Tool: tool, RequestID: requestID,
		Decision: decision, Reason: reason,
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		return PendingActionView{}, ErrUnavailable
	}
	subject := sanitizeMCPText(target.Subject, 80)
	if subject == "" {
		subject = sanitizeMCPText(target.Username, 80)
	}
	var summary string
	if decision == "approve" {
		summary = sanitizeMCPText(fmt.Sprintf("Одобрить заявку %s %s (%s)", target.Kind, requestID, subject), 512)
	} else {
		summary = sanitizeMCPText(fmt.Sprintf("Отклонить заявку %s %s (%s): %s", target.Kind, requestID, subject, reason), 512)
	}
	action, err := b.Auth.Accounts.CreateMCPPendingAction(ctx, accounts.CreateMCPPendingActionInput{
		ActorID: p.ActorID, TokenID: p.TokenID, OperationID: operationID,
		Tool: tool, TargetID: requestID,
		Params: encoded, ParamsDigest: mcpParamsDigest(encoded), Summary: summary,
		TTL: accounts.MCPPendingActionTTL, Now: mcpNowTime(b),
	})
	if err != nil {
		return PendingActionView{}, mapMCPPendingError(err)
	}
	return pendingActionView(action), nil
}

type mcpExportProfileParams struct {
	OperationID string `json:"operation_id"`
	Tool        string `json:"tool"`
	ProfileID   string `json:"profile_id"`
}

// PrepareExportProfile validates the profile export intent and stores a
// pending action. It does not run the runtime exporter and returns no
// configuration, QR or connection link; execution happens only after Telegram
// confirmation and produces a one-time file/QR artifact.
func (b *NodeBackend) PrepareExportProfile(ctx context.Context, p Principal, profileID, operationID string) (PendingActionView, error) {
	if b == nil || b.Auth == nil || b.Auth.Accounts == nil || b.Store == nil || b.NodeID == "" {
		return PendingActionView{}, ErrUnavailable
	}
	if p.Role != "user" || !mcpaccess.HasScope(p.Scopes, mcpaccess.ScopeProfilesExport) ||
		!trust.RoleAllows(p.Role, "self:profile:export") || p.TokenID == "" {
		return PendingActionView{}, ErrForbidden
	}
	profileID = strings.TrimSpace(profileID)
	if !validID(profileID) {
		return PendingActionView{}, ErrInvalid
	}
	operationID = strings.TrimSpace(operationID)
	if operationID == "" {
		operationID = newMCPOperationID()
	} else if !validID(operationID) {
		return PendingActionView{}, ErrInvalid
	}
	if _, err := httpapi.ResolveExportableProfile(ctx, b.Store, b.NodeID, p.ActorID, profileID); err != nil {
		switch {
		case errors.Is(err, httpapi.ErrExportProfileNotFound):
			return PendingActionView{}, ErrNotFound
		case errors.Is(err, httpapi.ErrExportProfileNotEligible):
			return PendingActionView{}, ErrConflict
		default:
			return PendingActionView{}, ErrUnavailable
		}
	}
	params := mcpExportProfileParams{
		OperationID: operationID, Tool: "prepare_export_profile", ProfileID: profileID,
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		return PendingActionView{}, ErrUnavailable
	}
	name := profileID
	if view, err := b.Store.ProfileView(ctx, profileID); err == nil && strings.TrimSpace(view.Name) != "" {
		name = view.Name
	}
	summary := sanitizeMCPText(fmt.Sprintf("Экспортировать конфигурацию профиля «%s» (%s)", name, profileID), 512)
	action, err := b.Auth.Accounts.CreateMCPPendingAction(ctx, accounts.CreateMCPPendingActionInput{
		ActorID: p.ActorID, TokenID: p.TokenID, OperationID: operationID,
		Tool: "prepare_export_profile", TargetID: profileID,
		Params: encoded, ParamsDigest: mcpParamsDigest(encoded), Summary: summary,
		TTL: accounts.MCPPendingActionTTL, Now: mcpNowTime(b),
	})
	if err != nil {
		return PendingActionView{}, mapMCPPendingError(err)
	}
	return pendingActionView(action), nil
}

type mcpRequestDecisionParams struct {
	OperationID string `json:"operation_id"`
	Tool        string `json:"tool"`
	RequestID   string `json:"request_id"`
	Decision    string `json:"decision"`
	Reason      string `json:"reason,omitempty"`
}

// PrepareApproveRequest prepares an admin approval of a pending registration
// or password-reset request without executing it.
func (b *NodeBackend) PrepareApproveRequest(ctx context.Context, p Principal, requestID, operationID string) (PendingActionView, error) {
	return b.prepareRequestDecision(ctx, p, requestID, "", operationID, "approve")
}

// PrepareRejectRequest prepares an admin rejection of a pending request. A
// non-empty trimmed reason is mandatory.
func (b *NodeBackend) PrepareRejectRequest(ctx context.Context, p Principal, requestID, reason, operationID string) (PendingActionView, error) {
	return b.prepareRequestDecision(ctx, p, requestID, reason, operationID, "reject")
}
