package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// ClientAPI exposes the session-authenticated Web Admin/Web ЛК/TMA read and
// self routes required by the client SDK. Mutations go through
// POST /api/v1/session/commands.
type ClientReadRegistry interface {
	ListGrantV3(context.Context, string, string) ([]trust.GrantV3Record, error)
	ListNodes(context.Context) ([]trust.NodeRecord, error)
	HasActiveGrant(context.Context, string, string, time.Time) (bool, error)
}

type ClientAPI struct {
	Auth            *AuthService
	Store           *storage.Store
	Catalog         *catalog.Catalog
	Registry        ClientReadRegistry
	Freshness       *trust.Freshness
	NodeID          string
	ClusterID       string
	CollectorURL    string
	CollectorToken  string
	HTTPClient      *http.Client
	Now             func() time.Time
	OperatorAllowed func(*http.Request) bool
	Admin           *admin.Store
}

func (c *ClientAPI) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *ClientAPI) session(w http.ResponseWriter, r *http.Request) (session.Session, bool) {
	s, _, ok := c.Auth.AuthorizeSession(w, r, false)
	return s, ok
}

func adminRole(role string) bool { return role == "admin" }

// requirePermission enforces the role policy for read routes. The role comes
// from the authenticated Node session; no per-action signed grant is needed.
func (c *ClientAPI) requirePermission(w http.ResponseWriter, _ *http.Request, s session.Session, actions ...string) bool {
	for _, action := range actions {
		if trust.RoleAllows(s.Role, action) {
			return true
		}
	}
	action := ""
	if len(actions) > 0 {
		action = actions[0]
	}
	writeAuthErrorAction(w, http.StatusForbidden, "permission_denied", "permission denied", action)
	return false
}

func RegisterClientRoutes(mux *http.ServeMux, c *ClientAPI) error {
	if mux == nil || c == nil || c.Auth == nil || c.Store == nil {
		return errors.New("client API dependencies are required")
	}
	c.registerSessionRoutes(mux)
	c.registerProfileRoutes(mux)
	c.registerNodeReadRoutes(mux)
	c.registerBillingRoutes(mux)
	c.registerRoutingProposalRoutes(mux)
	return nil
}
