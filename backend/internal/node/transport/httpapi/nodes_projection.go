package httpapi

import (
	"context"
	"sort"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// NodeView is the safe node read projection shared by the Admin route and the
// MCP read tools. It contains no secrets, private keys or Collector tokens.
type NodeView struct {
	ID        string   `json:"id"`
	Name      string   `json:"name,omitempty"`
	Country   string   `json:"country,omitempty"`
	Role      string   `json:"role"`
	Address   string   `json:"address"`
	Access    string   `json:"access"`
	Protocols []string `json:"protocols"`
	Profiles  int      `json:"profiles"`
	Online    bool     `json:"online"`
	Status    string   `json:"status,omitempty"`
	Version   uint64   `json:"version,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// ListNodesView builds the node list projection from the trust registry and
// local admin metadata. Membership registry records are merged with applied
// node metadata and the local Owner node.
func ListNodesView(ctx context.Context, registry interface {
	ListNodes(context.Context) ([]trust.NodeRecord, error)
}, adminStore *admin.Store, store *storage.Store, nodeID string) ([]NodeView, error) {
	profileCount := 0
	if store != nil {
		if views, err := store.ListProfileViews(ctx); err == nil {
			profileCount = len(views)
		}
	}
	type nodeView struct {
		NodeView
		registry bool
		metadata bool
	}
	nodes := []nodeView{}
	byID := map[string]*nodeView{}
	get := func(id string) *nodeView {
		if n, ok := byID[id]; ok {
			return n
		}
		n := &nodeView{NodeView: NodeView{ID: id, Name: id, Address: id, Protocols: []string{}}}
		byID[id] = n
		return n
	}
	if registry != nil {
		records, err := registry.ListNodes(ctx)
		if err != nil {
			return nil, err
		}
		for _, rec := range records {
			id := rec.NodeID
			if id == "" {
				id = rec.Subject
			}
			if id == "" {
				continue
			}
			n := get(id)
			n.registry = true
			n.Role = "Node"
			n.Access = "public"
			n.Status = rec.Status
			n.Online = rec.Status == "Active"
			if !n.Online {
				n.Error = "membership revoked"
			}
		}
	}
	if adminStore != nil {
		metas, err := adminStore.ListNodeMetadata(ctx)
		if err != nil {
			return nil, err
		}
		for _, m := range metas {
			n := get(m.ID)
			n.metadata = true
			n.Role, n.Address, n.Access, n.Protocols = m.Role, m.Address, m.Access, m.Protocols
			if m.Name != "" {
				n.Name = m.Name
			}
			n.Country = m.Country
			n.Version = m.Version
			if n.Status == "" || n.Status == "Active" {
				n.Status = "Applied"
			}
			if n.Online {
				n.Error = ""
			} else if n.Error == "" {
				n.Error = "identity enrollment required"
			}
		}
	}
	if nodeID != "" {
		self := get(nodeID)
		if !self.metadata {
			self.Role = "Owner"
			self.Access = "admin"
			if !self.registry {
				self.Online = true
			}
			if self.Online {
				self.Error = ""
			}
			if len(self.Protocols) == 0 {
				self.Protocols = []string{"awg", "hy2", "mieru"}
			}
			if self.Status == "" || self.Status == "Active" {
				self.Status = "Applied"
			}
		}
		self.Profiles = profileCount
		if self.Status == "" {
			self.Status = "Applied"
		}
	}
	for _, n := range byID {
		if n.Role == "" {
			n.Role = "Node"
		}
		if n.Protocols == nil {
			n.Protocols = []string{}
		}
		nodes = append(nodes, *n)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	out := make([]NodeView, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.NodeView)
	}
	return out, nil
}
