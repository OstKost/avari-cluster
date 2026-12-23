package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// ToolAccess lists the token scopes and role actions required for one role.
type ToolAccess struct {
	Scopes  []string `json:"scopes"`
	Actions []string `json:"actions"`
}

// ToolSpec is the MCP tools/list projection and versioned manifest entry.
type ToolSpec struct {
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Access      map[string]ToolAccess `json:"access"`
	InputSchema map[string]any        `json:"inputSchema"`
}

// ToolManifest is the versioned v1 MCP tool contract. It contains only
// implemented tools; later write/export tools extend a new manifest version.
type ToolManifest struct {
	Manifest        string     `json:"manifest"`
	ProtocolVersion string     `json:"protocol_version"`
	Tools           []ToolSpec `json:"tools"`
}

type toolDef struct {
	ToolSpec
	parse func(json.RawMessage) (args any, detail string, err error)
	call  func(ctx context.Context, backend Backend, p Principal, args any) (any, error)
}

func emptySchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{},
		"additionalProperties": false,
	}
}

func idSchema(field, description string) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			field: map[string]any{
				"type": "string", "minLength": 1, "maxLength": 128, "description": description,
			},
		},
		"required":             []string{field},
		"additionalProperties": false,
	}
}

func access(role, scope, action string) map[string]ToolAccess {
	scopes := []string{}
	actions := []string{}
	if scope != "" {
		scopes = append(scopes, scope)
	}
	if action != "" {
		actions = append(actions, action)
	}
	return map[string]ToolAccess{role: {Scopes: scopes, Actions: actions}}
}

func bothAccess() map[string]ToolAccess {
	return map[string]ToolAccess{
		"user":  {Scopes: []string{}, Actions: []string{}},
		"admin": {Scopes: []string{}, Actions: []string{}},
	}
}

func decodeStrictArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return errors.New("arguments must be an object")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("arguments must be one JSON object")
	}
	return nil
}

func validID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func parseNoArgs(raw json.RawMessage) (any, string, error) {
	if err := decodeStrictArgs(raw, &struct{}{}); err != nil {
		return nil, "", err
	}
	return struct{}{}, "", nil
}

type profileArg struct {
	ProfileID string `json:"profile_id"`
}

func parseProfileArgs(raw json.RawMessage) (any, string, error) {
	var args profileArg
	if err := decodeStrictArgs(raw, &args); err != nil || !validID(args.ProfileID) {
		return nil, "", errors.New("invalid arguments")
	}
	return args, "profile_id=" + args.ProfileID, nil
}

type operationArg struct {
	OperationID string `json:"operation_id"`
}

func parseOperationArgs(raw json.RawMessage) (any, string, error) {
	var args operationArg
	if err := decodeStrictArgs(raw, &args); err != nil || !validID(args.OperationID) {
		return nil, "", errors.New("invalid arguments")
	}
	return args, "operation_id=" + args.OperationID, nil
}

type requestArg struct {
	RequestID string `json:"request_id"`
}

func parseRequestArgs(raw json.RawMessage) (any, string, error) {
	var args requestArg
	if err := decodeStrictArgs(raw, &args); err != nil || !validID(args.RequestID) {
		return nil, "", errors.New("invalid arguments")
	}
	return args, "request_id=" + args.RequestID, nil
}

type nodeArg struct {
	NodeID string `json:"node_id"`
}

func parseNodeArgs(raw json.RawMessage) (any, string, error) {
	var args nodeArg
	if err := decodeStrictArgs(raw, &args); err != nil || !validID(args.NodeID) {
		return nil, "", errors.New("invalid arguments")
	}
	return args, "node_id=" + args.NodeID, nil
}

type listRequestsArgs struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

func parseListRequestsArgs(raw json.RawMessage) (any, string, error) {
	var args listRequestsArgs
	if err := decodeStrictArgs(raw, &args); err != nil {
		return nil, "", errors.New("invalid arguments")
	}
	switch args.Kind {
	case "", "registration", "password_reset":
	default:
		return nil, "", errors.New("invalid arguments")
	}
	switch args.Status {
	case "", "New", "Approved", "Rejected":
	default:
		return nil, "", errors.New("invalid arguments")
	}
	return args, "", nil
}

func newToolDefs() []toolDef {
	listRequestsSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"kind": map[string]any{
				"type": "string", "enum": []string{"registration", "password_reset"},
				"description": "Optional request kind filter",
			},
			"status": map[string]any{
				"type": "string", "enum": []string{"New", "Approved", "Rejected"},
				"description": "Optional request status filter",
			},
		},
		"additionalProperties": false,
	}
	return []toolDef{
		{
			ToolSpec: ToolSpec{
				Name:        "get_me",
				Description: "Return the authenticated actor id, role, Telegram binding flag and token scopes.",
				Access:      bothAccess(),
				InputSchema: emptySchema(),
			},
			parse: parseNoArgs,
			call: func(_ context.Context, _ Backend, p Principal, _ any) (any, error) {
				scopes := p.Scopes
				if scopes == nil {
					scopes = []string{}
				}
				return map[string]any{
					"actor_id": p.ActorID, "role": p.Role,
					"telegram_bound": true, "scopes": scopes,
				}, nil
			},
		},
		{
			ToolSpec: ToolSpec{
				Name:        "list_profiles",
				Description: "List profiles owned by the authenticated user, including pending self-service views.",
				Access:      access("user", mcpaccess.ScopeProfilesRead, "self:profile:read"),
				InputSchema: emptySchema(),
			},
			parse: parseNoArgs,
			call: func(ctx context.Context, b Backend, p Principal, _ any) (any, error) {
				return b.ListProfiles(ctx, p.ActorID)
			},
		},
		{
			ToolSpec: ToolSpec{
				Name:        "get_profile",
				Description: "Return one profile owned by the authenticated user by profile_id.",
				Access:      access("user", mcpaccess.ScopeProfilesRead, "self:profile:read"),
				InputSchema: idSchema("profile_id", "Own profile identifier"),
			},
			parse: parseProfileArgs,
			call: func(ctx context.Context, b Backend, p Principal, args any) (any, error) {
				return b.GetProfile(ctx, p.ActorID, args.(profileArg).ProfileID)
			},
		},
		{
			ToolSpec: ToolSpec{
				Name:        "get_availability",
				Description: "Return safe availability information for the local Owner node.",
				Access:      access("user", mcpaccess.ScopeProfilesRead, "self:profile:read"),
				InputSchema: emptySchema(),
			},
			parse: parseNoArgs,
			call: func(ctx context.Context, b Backend, p Principal, _ any) (any, error) {
				return b.GetAvailability(ctx, p.ActorID)
			},
		},
		{
			ToolSpec: ToolSpec{
				Name:        "get_limits",
				Description: "Return safe effective account and role limits for the authenticated user.",
				Access:      access("user", mcpaccess.ScopeProfilesRead, "self:profile:read"),
				InputSchema: emptySchema(),
			},
			parse: parseNoArgs,
			call: func(ctx context.Context, b Backend, p Principal, _ any) (any, error) {
				return b.GetLimits(ctx, p.ActorID, p.Role)
			},
		},
		{
			ToolSpec: ToolSpec{
				Name:        "get_operation",
				Description: "Return a safe operation status summary. Users see only their own operations; administrators may inspect any operation.",
				Access: map[string]ToolAccess{
					"user":  {Scopes: []string{mcpaccess.ScopeProfilesRead}, Actions: []string{"self:profile:read"}},
					"admin": {Scopes: []string{mcpaccess.ScopeOperationsRead}, Actions: []string{"operation:read"}},
				},
				InputSchema: idSchema("operation_id", "Operation identifier"),
			},
			parse: parseOperationArgs,
			call: func(ctx context.Context, b Backend, p Principal, args any) (any, error) {
				return b.GetOperation(ctx, p.ActorID, p.Role, args.(operationArg).OperationID)
			},
		},
		{
			ToolSpec: ToolSpec{
				Name:        "list_requests",
				Description: "List registration and password-reset requests for administrators, optionally filtered by kind or status.",
				Access:      access("admin", mcpaccess.ScopeRequestsRead, "request:read"),
				InputSchema: listRequestsSchema,
			},
			parse: parseListRequestsArgs,
			call: func(ctx context.Context, b Backend, _ Principal, args any) (any, error) {
				filter := args.(listRequestsArgs)
				list, err := b.ListRequests(ctx)
				if err != nil {
					return nil, err
				}
				out := make([]httpapi.RegistrationRequestView, 0, len(list))
				for _, item := range list {
					if filter.Kind != "" && item.Kind != filter.Kind {
						continue
					}
					if filter.Status != "" && item.Status != filter.Status {
						continue
					}
					out = append(out, item)
				}
				return map[string]any{"requests": out}, nil
			},
		},
		{
			ToolSpec: ToolSpec{
				Name:        "get_request",
				Description: "Return one registration or password-reset request by request_id without secrets.",
				Access:      access("admin", mcpaccess.ScopeRequestsRead, "request:read"),
				InputSchema: idSchema("request_id", "Request identifier"),
			},
			parse: parseRequestArgs,
			call: func(ctx context.Context, b Backend, _ Principal, args any) (any, error) {
				id := args.(requestArg).RequestID
				list, err := b.ListRequests(ctx)
				if err != nil {
					return nil, err
				}
				for _, item := range list {
					if item.ID == id {
						return item, nil
					}
				}
				return nil, ErrNotFound
			},
		},
		{
			ToolSpec: ToolSpec{
				Name:        "list_nodes",
				Description: "List safe node metadata known to the cluster without secrets.",
				Access:      access("admin", mcpaccess.ScopeServersRead, "node:read"),
				InputSchema: emptySchema(),
			},
			parse: parseNoArgs,
			call: func(ctx context.Context, b Backend, _ Principal, _ any) (any, error) {
				nodes, err := b.ListNodes(ctx)
				if err != nil {
					return nil, err
				}
				return map[string]any{"nodes": nodes}, nil
			},
		},
		{
			ToolSpec: ToolSpec{
				Name:        "get_node",
				Description: "Return safe metadata for one node by node_id.",
				Access:      access("admin", mcpaccess.ScopeServersRead, "node:read"),
				InputSchema: idSchema("node_id", "Node identifier"),
			},
			parse: parseNodeArgs,
			call: func(ctx context.Context, b Backend, _ Principal, args any) (any, error) {
				id := args.(nodeArg).NodeID
				nodes, err := b.ListNodes(ctx)
				if err != nil {
					return nil, err
				}
				for _, node := range nodes {
					if node.ID == id {
						return node, nil
					}
				}
				return nil, ErrNotFound
			},
		},
		{
			ToolSpec: ToolSpec{
				Name:        "check_servers",
				Description: "Return a read-only aggregate of node status, Collector monitoring availability and trust freshness.",
				Access:      access("admin", mcpaccess.ScopeServersRead, "node:read"),
				InputSchema: emptySchema(),
			},
			parse: parseNoArgs,
			call: func(ctx context.Context, b Backend, p Principal, _ any) (any, error) {
				return b.CheckServers(ctx, p.ActorID)
			},
		},
	}
}

func toolAllowed(def toolDef, p Principal) bool {
	req, ok := def.Access[p.Role]
	if !ok {
		return false
	}
	for _, scope := range req.Scopes {
		if !mcpaccess.HasScope(p.Scopes, scope) {
			return false
		}
	}
	for _, action := range req.Actions {
		if !trust.RoleAllows(p.Role, action) {
			return false
		}
	}
	return true
}

// ToolsManifest returns the versioned v1 tool contract derived from the same
// registry used by tools/list.
func ToolsManifest() ToolManifest {
	defs := newToolDefs()
	tools := make([]ToolSpec, 0, len(defs))
	for _, def := range defs {
		tools = append(tools, def.ToolSpec)
	}
	return ToolManifest{
		Manifest:        "avari-mcp-tools-v1",
		ProtocolVersion: protocolVersion,
		Tools:           tools,
	}
}

func findTool(defs []toolDef, name string) (toolDef, bool) {
	for _, def := range defs {
		if def.Name == name {
			return def, true
		}
	}
	return toolDef{}, false
}
