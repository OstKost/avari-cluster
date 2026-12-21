package admin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type NodeConfig struct {
	ID         string `json:"id"`
	Role       string `json:"role"`
	Access     string `json:"access,omitempty"`
	GateURL    string `json:"gate_url"`
	TokenFile  string `json:"token_file"`
	ServerHost string `json:"server_host,omitempty"`
}

type Config struct {
	Listen            string       `json:"listen"`
	TLSCert           string       `json:"tls_cert,omitempty"`
	TLSKey            string       `json:"tls_key,omitempty"`
	AdminPasswordFile string       `json:"admin_password_file,omitempty"`
	AdminTokenFile    string       `json:"admin_token_file,omitempty"`
	StateFile         string       `json:"state_file"`
	AuditFile         string       `json:"audit_file,omitempty"`
	AllowedOrigins    []string     `json:"allowed_origins,omitempty"`
	EntryNode         string       `json:"entry_node"`
	TimeoutSeconds    int          `json:"timeout_seconds,omitempty"`
	Nodes             []NodeConfig `json:"nodes"`
}

type node struct {
	cfg  NodeConfig
	gate *GateClient
}

type Service struct {
	cfg      Config
	nodes    map[string]*node
	order    []string
	entry    *node
	state    *stateStore
	auditLog *auditStore
	password string
	token    string
	timeout  time.Duration

	sessionMu sync.Mutex
	sessions  map[string]time.Time
	now       func() time.Time
}

var nodeIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)
var userNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)

func resolvePath(base, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, errors.New("admin config unavailable")
	}
	var cfg Config
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF {
		return Config{}, errors.New("admin config invalid")
	}
	base := filepath.Dir(path)
	cfg.TLSCert = resolvePath(base, cfg.TLSCert)
	cfg.TLSKey = resolvePath(base, cfg.TLSKey)
	cfg.AdminPasswordFile = resolvePath(base, cfg.AdminPasswordFile)
	cfg.AdminTokenFile = resolvePath(base, cfg.AdminTokenFile)
	cfg.StateFile = resolvePath(base, cfg.StateFile)
	cfg.AuditFile = resolvePath(base, cfg.AuditFile)
	for i := range cfg.Nodes {
		cfg.Nodes[i].TokenFile = resolvePath(base, cfg.Nodes[i].TokenFile)
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8080"
	}
	if cfg.TimeoutSeconds == 0 {
		cfg.TimeoutSeconds = 8
	}
	if cfg.TimeoutSeconds < 1 || cfg.TimeoutSeconds > 60 {
		return Config{}, errors.New("invalid timeout")
	}
	if len(cfg.AllowedOrigins) == 0 {
		cfg.AllowedOrigins = []string{"*"}
	}
	if cfg.StateFile == "" {
		return Config{}, errors.New("state_file required")
	}
	if cfg.AuditFile == "" {
		cfg.AuditFile = defaultAuditPath(cfg.StateFile)
	}
	if (cfg.TLSCert == "") != (cfg.TLSKey == "") {
		return Config{}, errors.New("both TLS cert and key required")
	}
	return cfg, nil
}

func New(cfg Config) (*Service, error) {
	if cfg.StateFile == "" || len(cfg.Nodes) == 0 {
		return nil, errors.New("state_file and nodes required")
	}
	if (cfg.TLSCert == "") != (cfg.TLSKey == "") {
		return nil, errors.New("both TLS cert and key required")
	}
	if cfg.AdminPasswordFile == "" && cfg.AdminTokenFile == "" {
		return nil, errors.New("admin_password_file or admin_token_file required")
	}
	if cfg.TimeoutSeconds == 0 {
		cfg.TimeoutSeconds = 8
	}
	if cfg.TimeoutSeconds < 1 || cfg.TimeoutSeconds > 60 {
		return nil, errors.New("invalid timeout")
	}
	if cfg.AuditFile == "" {
		cfg.AuditFile = defaultAuditPath(cfg.StateFile)
	}
	s := &Service{
		cfg:      cfg,
		nodes:    map[string]*node{},
		state:    nil,
		auditLog: nil,
		timeout:  time.Duration(cfg.TimeoutSeconds) * time.Second,
		sessions: map[string]time.Time{},
		now:      time.Now,
	}
	if cfg.AdminPasswordFile != "" {
		raw, err := os.ReadFile(cfg.AdminPasswordFile)
		if err != nil || len(raw) > 4096 {
			return nil, errors.New("admin password file unavailable")
		}
		s.password = strings.TrimSpace(string(raw))
		if s.password == "" {
			return nil, errors.New("admin password file empty")
		}
	}
	if cfg.AdminTokenFile != "" {
		raw, err := os.ReadFile(cfg.AdminTokenFile)
		if err != nil || len(raw) > 4096 {
			return nil, errors.New("admin token file unavailable")
		}
		s.token = strings.TrimSpace(string(raw))
		if s.token == "" {
			return nil, errors.New("admin token file empty")
		}
	}
	for _, nc := range cfg.Nodes {
		if nc.Access == "" {
			nc.Access = "public"
		}
		if nc.Access != "public" && nc.Access != "exclusive" && nc.Access != "admin" {
			return nil, errors.New("invalid node access")
		}
		if !nodeIDPattern.MatchString(nc.ID) || (nc.Role != "entry" && nc.Role != "exit") || nc.ServerHost != "" && strings.ContainsAny(nc.ServerHost, " \t\r\n/") {
			return nil, errors.New("invalid node config")
		}
		if _, exists := s.nodes[nc.ID]; exists {
			return nil, errors.New("duplicate node ID")
		}
		gate, err := NewGateClient(nc.GateURL, nc.TokenFile)
		if err != nil {
			return nil, errors.New("invalid gate node: " + nc.ID)
		}
		n := &node{cfg: nc, gate: gate}
		s.nodes[nc.ID] = n
		s.order = append(s.order, nc.ID)
		if nc.ID == cfg.EntryNode {
			if nc.Role != "entry" {
				return nil, errors.New("entry_node must have entry role")
			}
			s.entry = n
		}
	}
	if s.entry == nil {
		return nil, errors.New("entry_node not found")
	}
	state, err := loadState(cfg.StateFile)
	if err != nil {
		return nil, err
	}
	if err := state.migrateLegacyKeys(s.entry.cfg.ID); err != nil {
		return nil, err
	}
	s.state = state
	s.auditLog = newAuditStore(cfg.AuditFile)
	return s, nil
}

func (s *Service) timeoutContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), s.timeout)
}

func (s *Service) targetNode(w http.ResponseWriter, r *http.Request) (*node, bool) {
	q := r.URL.Query()
	for key, values := range q {
		if key != "node" || len(values) != 1 || values[0] == "" {
			writeError(w, http.StatusBadRequest, "invalid query")
			return nil, false
		}
	}
	id := q.Get("node")
	if id == "" {
		return s.entry, true
	}
	n, ok := s.nodes[id]
	if !ok {
		writeError(w, http.StatusNotFound, "node not found")
		return nil, false
	}
	return n, true
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.root)
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("POST /api/v1/auth/logout", s.auth(s.logout))
	mux.HandleFunc("GET /api/v1/nodes", s.auth(s.listNodes))
	mux.HandleFunc("GET /api/v1/nodes/{id}", s.auth(s.getNode))
	mux.HandleFunc("GET /api/v1/nodes/{id}/cascades", s.auth(s.nodeCascades))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/cascades/{protocol}", s.auth(s.cascadeOperation("apply")))
	mux.HandleFunc("POST /api/v1/nodes/{id}/cascades/{protocol}/switch", s.auth(s.cascadeOperation("switch")))
	mux.HandleFunc("POST /api/v1/nodes/{id}/cascades/{protocol}/block", s.auth(s.cascadeOperation("block")))
	mux.HandleFunc("POST /api/v1/nodes/{id}/cascades/{protocol}/refresh", s.auth(s.cascadeOperation("refresh")))
	mux.HandleFunc("POST /api/v1/nodes/{id}/services/{protocol}", s.auth(s.controlNodeService))
	mux.HandleFunc("GET /api/v1/users", s.auth(s.listUsers))
	mux.HandleFunc("POST /api/v1/users", s.auth(s.createUser))
	mux.HandleFunc("DELETE /api/v1/users/{name}", s.auth(s.deleteUser))
	mux.HandleFunc("POST /api/v1/users/{name}/password", s.auth(s.resetUserPassword))
	mux.HandleFunc("POST /api/v1/users/{name}/profiles/export", s.auth(s.exportProfiles))
	mux.HandleFunc("GET /api/v1/operations", s.auth(s.listOperations))
	return s.cors(s.audit(mux))
}

func (s *Service) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && s.originAllowed(origin) {
			if s.cfg.AllowedOrigins[0] == "*" {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) originAllowed(origin string) bool {
	for _, allowed := range s.cfg.AllowedOrigins {
		if allowed == "*" || allowed == origin {
			return true
		}
	}
	return false
}

type errorResponse struct {
	Error   string `json:"error"`
	Code    string `json:"code,omitempty"`
	Details any    `json:"details,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

func writeDetailedError(w http.ResponseWriter, status int, message string, details any) {
	writeJSON(w, status, errorResponse{Error: message, Details: details})
}

func (s *Service) root(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "avari-admin",
		"status":  "ok",
		"nodes":   len(s.nodes),
		"api":     "/api/v1",
		"health":  "/healthz",
	})
}

func (s *Service) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "nodes": len(s.nodes)})
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any, optional bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		if optional {
			return true
		}
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	return true
}

func newSessionToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

func (s *Service) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := r.Header.Get("Authorization")
		scheme, token, ok := strings.Cut(raw, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || len(token) > 4096 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if s.token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) == 1 {
			next(w, r)
			return
		}
		now := s.now()
		s.sessionMu.Lock()
		for key, expires := range s.sessions {
			if !now.Before(expires) {
				delete(s.sessions, key)
			}
		}
		expires, exists := s.sessions[token]
		s.sessionMu.Unlock()
		if !exists || !now.Before(expires) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if s.password == "" {
		writeError(w, http.StatusNotFound, "password login is not configured")
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &input, false) {
		return
	}
	if len(input.Password) > 1024 || subtle.ConstantTimeCompare([]byte(input.Password), []byte(s.password)) != 1 {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	token, err := newSessionToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "session unavailable")
		return
	}
	expires := s.now().Add(24 * time.Hour)
	s.sessionMu.Lock()
	s.sessions[token] = expires
	s.sessionMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "expires_at": expires.UTC().Format(time.RFC3339)})
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	_, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	s.sessionMu.Lock()
	delete(s.sessions, token)
	s.sessionMu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

type nodeView struct {
	ID                string          `json:"id"`
	Role              string          `json:"role"`
	Access            string          `json:"access"`
	Online            bool            `json:"online"`
	Protocols         []string        `json:"protocols,omitempty"`
	Capabilities      *Capabilities   `json:"capabilities,omitempty"`
	Status            *GateStatus     `json:"status,omitempty"`
	Error             string          `json:"error,omitempty"`
	ErrorCode         string          `json:"error_code,omitempty"`
	Cascades          json.RawMessage `json:"cascades,omitempty"`
	CascadesError     string          `json:"cascades_error,omitempty"`
	CapabilitiesError string          `json:"capabilities_error,omitempty"`
}

func (s *Service) fetchNode(ctx context.Context, n *node, withCascades bool) nodeView {
	view := nodeView{ID: n.cfg.ID, Role: n.cfg.Role, Access: n.cfg.Access}
	status, err := n.gate.Status(ctx)
	if err != nil {
		view.Error, view.ErrorCode = gateMessage(err), gateCode(err)
		return view
	}
	view.Online = true
	view.Status = &status
	view.Protocols = status.installedProtocols()
	if caps, err := n.gate.Capabilities(ctx); err == nil {
		view.Capabilities = &caps
	} else {
		view.CapabilitiesError = gateMessage(err)
	}
	if withCascades {
		if raw, err := n.gate.ListCascades(ctx); err == nil {
			view.Cascades = raw
		} else {
			view.CascadesError = gateMessage(err)
		}
	}
	return view
}

func (s *Service) listNodes(w http.ResponseWriter, r *http.Request) {
	views := make([]nodeView, len(s.order))
	var wg sync.WaitGroup
	for i, id := range s.order {
		wg.Add(1)
		go func(i int, n *node) {
			defer wg.Done()
			ctx, cancel := s.timeoutContext(r)
			defer cancel()
			views[i] = s.fetchNode(ctx, n, false)
		}(i, s.nodes[id])
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, map[string]any{"nodes": views})
}

func (s *Service) getNode(w http.ResponseWriter, r *http.Request) {
	n, ok := s.nodes[r.PathValue("id")]
	if !ok {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	ctx, cancel := s.timeoutContext(r)
	defer cancel()
	writeJSON(w, http.StatusOK, s.fetchNode(ctx, n, true))
}

func (s *Service) nodeCascades(w http.ResponseWriter, r *http.Request) {
	n, ok := s.nodes[r.PathValue("id")]
	if !ok {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	ctx, cancel := s.timeoutContext(r)
	defer cancel()
	raw, err := n.gate.ListCascades(ctx)
	if err != nil {
		writeGateError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(raw, '\n'))
}

func writeGateError(w http.ResponseWriter, err error) {
	var ge *GateError
	status := http.StatusBadGateway
	message := "gate unavailable"
	if errors.As(err, &ge) {
		switch ge.Status {
		case http.StatusBadRequest:
			status = http.StatusBadRequest
		case http.StatusNotFound:
			status = http.StatusNotFound
		case http.StatusConflict:
			status = http.StatusConflict
		}
		message = "gate request failed"
		writeDetailedError(w, status, message, map[string]string{"code": gateCode(err), "message": gateMessage(err)})
		return
	}
	writeDetailedError(w, status, message, map[string]string{"code": gateCode(err), "message": gateMessage(err)})
}

type userView struct {
	Name      string   `json:"name"`
	Protocols []string `json:"protocols"`
}

type userListResult struct {
	NodeID   string     `json:"node_id"`
	Users    []userView `json:"users"`
	Warnings []string   `json:"warnings,omitempty"`
}

func (s *Service) nodeUsers(ctx context.Context, n *node) (userListResult, GateStatus, error) {
	result := userListResult{NodeID: n.cfg.ID, Users: []userView{}}
	status, err := n.gate.Status(ctx)
	if err != nil {
		return result, status, err
	}
	users := map[string]map[string]bool{}
	add := func(protocol string, names []string) {
		for _, name := range names {
			if name == "" {
				continue
			}
			if users[name] == nil {
				users[name] = map[string]bool{}
			}
			users[name][protocol] = true
		}
	}
	if status.Mita.Installed {
		names, err := n.gate.ListMieruUsers(ctx)
		if err != nil {
			result.Warnings = append(result.Warnings, "mieru: "+gateMessage(err))
		} else {
			add("mieru", names)
		}
	}
	if status.Amneziawg.Installed {
		names, err := n.gate.ListAWGClients(ctx)
		if err != nil {
			result.Warnings = append(result.Warnings, "awg: "+gateMessage(err))
		} else {
			add("awg", names)
		}
	}
	if status.Vless.Installed && status.Vless.Configured {
		names, err := n.gate.ListVlessClients(ctx)
		if err != nil {
			result.Warnings = append(result.Warnings, "vless: "+gateMessage(err))
		} else {
			add("vless", names)
		}
	}
	if status.Hysteria.Installed && status.Hysteria.Configured {
		result.Warnings = append(result.Warnings, "hy2 uses shared server credentials; per-user revocation is unavailable")
	}
	for name, protocols := range users {
		view := userView{Name: name, Protocols: []string{}}
		for _, p := range []string{"mieru", "awg", "vless"} {
			if protocols[p] {
				view.Protocols = append(view.Protocols, p)
			}
		}
		result.Users = append(result.Users, view)
	}
	sortUsers(result.Users)
	return result, status, nil
}

func sortUsers(users []userView) {
	for i := 1; i < len(users); i++ {
		for j := i; j > 0 && users[j].Name < users[j-1].Name; j-- {
			users[j], users[j-1] = users[j-1], users[j]
		}
	}
}

func (s *Service) listUsers(w http.ResponseWriter, r *http.Request) {
	n, ok := s.targetNode(w, r)
	if !ok {
		return
	}
	ctx, cancel := s.timeoutContext(r)
	defer cancel()
	result, _, err := s.nodeUsers(ctx, n)
	if err != nil {
		writeGateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type createUserInput struct {
	Name     string `json:"name"`
	Password string `json:"password,omitempty"`
}

func generatePassword() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	for i := range raw {
		raw[i] = alphabet[int(raw[i])%len(alphabet)]
	}
	return string(raw), nil
}

type rollbackDetail struct {
	Protocol string `json:"protocol"`
	Code     string `json:"code,omitempty"`
	Message  string `json:"message"`
}

func (s *Service) createUser(w http.ResponseWriter, r *http.Request) {
	var input createUserInput
	if !decodeBody(w, r, &input, false) {
		return
	}
	if !userNamePattern.MatchString(input.Name) {
		writeError(w, http.StatusBadRequest, "invalid user name")
		return
	}
	if input.Password == "" {
		password, err := generatePassword()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "password generation failed")
			return
		}
		input.Password = password
	} else if len(input.Password) < 8 || len(input.Password) > 128 {
		writeError(w, http.StatusBadRequest, "password must be 8..128 characters")
		return
	}
	n, ok := s.targetNode(w, r)
	if !ok {
		return
	}
	ctx, cancel := s.timeoutContext(r)
	defer cancel()
	current, status, err := s.nodeUsers(ctx, n)
	if err != nil {
		writeGateError(w, err)
		return
	}
	for _, user := range current.Users {
		if user.Name == input.Name {
			writeError(w, http.StatusConflict, "user already exists")
			return
		}
	}
	protocols := []string{}
	if status.Mita.Installed {
		protocols = append(protocols, "mieru")
	}
	if status.Amneziawg.Installed {
		protocols = append(protocols, "awg")
	}
	if status.Vless.Installed && status.Vless.Configured {
		protocols = append(protocols, "vless")
	}
	if len(protocols) == 0 {
		writeError(w, http.StatusConflict, "no per-user protocols available on entry node")
		return
	}
	created := []string{}
	rollback := func() []rollbackDetail {
		var failures []rollbackDetail
		for i := len(created) - 1; i >= 0; i-- {
			cctx, cancel := context.WithTimeout(context.Background(), s.timeout)
			var err error
			switch created[i] {
			case "mieru":
				err = n.gate.DeleteMieruUser(cctx, input.Name)
			case "awg":
				err = n.gate.DeleteAWGClient(cctx, input.Name)
			case "vless":
				err = n.gate.DeleteVlessClient(cctx, input.Name)
			}
			cancel()
			if err != nil {
				failures = append(failures, rollbackDetail{Protocol: created[i], Code: gateCode(err), Message: gateMessage(err)})
			}
		}
		return failures
	}
	for _, protocol := range protocols {
		var err error
		switch protocol {
		case "mieru":
			err = n.gate.AddMieruUser(ctx, input.Name, input.Password)
		case "awg":
			err = n.gate.AddAWGClient(ctx, input.Name)
		case "vless":
			err = n.gate.AddVlessClient(ctx, input.Name)
		}
		if err != nil {
			rollbackFailures := rollback()
			writeDetailedError(w, http.StatusBadGateway, "user provisioning failed", map[string]any{
				"protocol":          protocol,
				"code":              gateCode(err),
				"message":           gateMessage(err),
				"rolled_back":       created,
				"rollback_failures": rollbackFailures,
			})
			return
		}
		created = append(created, protocol)
	}
	if err := s.state.Set(n.cfg.ID, input.Name, storedUser{Password: input.Password, CreatedAt: s.now().UTC()}); err != nil {
		rollbackFailures := rollback()
		writeDetailedError(w, http.StatusInternalServerError, "user state could not be saved", map[string]any{
			"rolled_back": created, "rollback_failures": rollbackFailures,
		})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"name": input.Name, "node_id": n.cfg.ID, "protocols": created, "warnings": current.Warnings,
	})
}

type deleteResult struct {
	NodeID   string            `json:"node_id"`
	Name     string            `json:"name"`
	Deleted  []string          `json:"deleted"`
	Missing  []string          `json:"missing"`
	Failures map[string]string `json:"failures,omitempty"`
	Warnings []string          `json:"warnings,omitempty"`
}

func (s *Service) deleteUser(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !userNamePattern.MatchString(name) {
		writeError(w, http.StatusBadRequest, "invalid user name")
		return
	}
	n, ok := s.targetNode(w, r)
	if !ok {
		return
	}
	statusCtx, statusCancel := s.timeoutContext(r)
	status, err := n.gate.Status(statusCtx)
	statusCancel()
	if err != nil {
		writeGateError(w, err)
		return
	}
	result := deleteResult{
		NodeID: n.cfg.ID, Name: name, Deleted: []string{}, Missing: []string{}, Failures: map[string]string{},
	}
	handle := func(protocol string, del func(context.Context) error) {
		ctx, cancel := s.timeoutContext(r)
		err := del(ctx)
		cancel()
		if err == nil {
			result.Deleted = append(result.Deleted, protocol)
			return
		}
		var ge *GateError
		if errors.As(err, &ge) && ge.Status == http.StatusNotFound {
			result.Missing = append(result.Missing, protocol)
			return
		}
		result.Failures[protocol] = gateCode(err) + ": " + gateMessage(err)
	}
	if status.Mita.Installed {
		handle("mieru", func(ctx context.Context) error { return n.gate.DeleteMieruUser(ctx, name) })
	}
	if status.Amneziawg.Installed {
		handle("awg", func(ctx context.Context) error { return n.gate.DeleteAWGClient(ctx, name) })
	}
	if status.Vless.Installed && status.Vless.Configured {
		handle("vless", func(ctx context.Context) error { return n.gate.DeleteVlessClient(ctx, name) })
	}
	if status.Hysteria.Installed && status.Hysteria.Configured {
		result.Warnings = append(result.Warnings, "hy2 uses shared server credentials; per-user revocation is unavailable")
	}
	if len(result.Failures) > 0 {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "user revocation incomplete", "details": result})
		return
	}
	if err := s.state.Delete(n.cfg.ID, name); err != nil {
		writeError(w, http.StatusInternalServerError, "user state could not be saved")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type exportInput struct {
	Password   string `json:"password,omitempty"`
	ServerHost string `json:"server_host,omitempty"`
}

func validServerHost(host string) bool {
	if host == "" || len(host) > 255 || strings.ContainsAny(host, " \t\r\n/\\") {
		return false
	}
	u, err := url.Parse("https://" + host)
	return err == nil && u.Host == host && u.Hostname() != ""
}

func (s *Service) exportProfiles(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !userNamePattern.MatchString(name) {
		writeError(w, http.StatusBadRequest, "invalid user name")
		return
	}
	var input exportInput
	if !decodeBody(w, r, &input, true) {
		return
	}
	if input.ServerHost != "" && !validServerHost(input.ServerHost) {
		writeError(w, http.StatusBadRequest, "invalid server host")
		return
	}
	n, ok := s.targetNode(w, r)
	if !ok {
		return
	}
	password := input.Password
	if password == "" {
		stored, ok := s.state.Get(n.cfg.ID, name)
		if !ok || stored.Password == "" {
			writeError(w, http.StatusConflict, "password required to export profiles")
			return
		}
		password = stored.Password
	}
	if len(password) > 1024 {
		writeError(w, http.StatusBadRequest, "invalid password")
		return
	}
	host := input.ServerHost
	if host == "" {
		host = n.cfg.ServerHost
	}
	ctx, cancel := s.timeoutContext(r)
	defer cancel()
	raw, err := n.gate.ExportBundle(ctx, name, password, host)
	if err != nil {
		var ge *GateError
		if errors.As(err, &ge) && ge.Status == http.StatusUnauthorized {
			writeDetailedError(w, http.StatusConflict, "profile export rejected by gate", map[string]string{"code": gateCode(err), "message": gateMessage(err)})
			return
		}
		writeGateError(w, err)
		return
	}
	normalized, err := normalizeBundle(raw, host)
	if err != nil {
		writeDetailedError(w, http.StatusBadGateway, "invalid gate bundle", map[string]string{"code": "invalid_gate_bundle", "message": "gate returned an invalid profile bundle"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(normalized, '\n'))
}

func validProtocol(protocol string) bool {
	switch protocol {
	case "mieru", "hy2", "awg", "vless":
		return true
	}
	return false
}

func validCascadeProtocol(protocol string) bool {
	switch protocol {
	case "mieru", "hy2", "awg":
		return true
	}
	return false
}

func readRawBody(w http.ResponseWriter, r *http.Request) (json.RawMessage, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	raw, err := io.ReadAll(r.Body)
	if err != nil || len(raw) == 0 || !json.Valid(raw) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return nil, false
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || object == nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return nil, false
	}
	return json.RawMessage(raw), true
}

func (s *Service) cascadeOperation(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n, ok := s.nodes[r.PathValue("id")]
		if !ok {
			writeError(w, http.StatusNotFound, "node not found")
			return
		}
		protocol := r.PathValue("protocol")
		if !validCascadeProtocol(protocol) {
			writeError(w, http.StatusBadRequest, "unsupported cascade protocol")
			return
		}
		body, ok := readRawBody(w, r)
		if !ok {
			return
		}
		ctx, cancel := s.timeoutContext(r)
		defer cancel()
		raw, err := n.gate.CascadeAction(ctx, protocol, action, body)
		if err != nil {
			writeGateError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(append(raw, '\n'))
	}
}

func (s *Service) controlNodeService(w http.ResponseWriter, r *http.Request) {
	n, ok := s.nodes[r.PathValue("id")]
	if !ok {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	protocol := r.PathValue("protocol")
	if !validProtocol(protocol) {
		writeError(w, http.StatusBadRequest, "unsupported protocol")
		return
	}
	var input struct {
		Action string `json:"action"`
	}
	if !decodeBody(w, r, &input, false) {
		return
	}
	if input.Action != "start" && input.Action != "stop" && input.Action != "restart" {
		writeError(w, http.StatusBadRequest, "invalid service action")
		return
	}
	ctx, cancel := s.timeoutContext(r)
	defer cancel()
	raw, err := n.gate.ControlService(ctx, protocol, input.Action)
	if err != nil {
		writeGateError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(raw, '\n'))
}

func (s *Service) resetUserPassword(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !userNamePattern.MatchString(name) {
		writeError(w, http.StatusBadRequest, "invalid user name")
		return
	}
	var input struct {
		Password string `json:"password,omitempty"`
	}
	if !decodeBody(w, r, &input, true) {
		return
	}
	if input.Password == "" {
		password, err := generatePassword()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "password generation failed")
			return
		}
		input.Password = password
	} else if len(input.Password) < 8 || len(input.Password) > 128 {
		writeError(w, http.StatusBadRequest, "password must be 8..128 characters")
		return
	}
	n, ok := s.targetNode(w, r)
	if !ok {
		return
	}
	statusCtx, statusCancel := s.timeoutContext(r)
	status, err := n.gate.Status(statusCtx)
	statusCancel()
	if err != nil {
		writeGateError(w, err)
		return
	}
	if !status.Mita.Installed {
		writeError(w, http.StatusConflict, "mieru is not installed on node")
		return
	}
	previous, hadPrevious := s.state.Get(n.cfg.ID, name)
	created := s.now().UTC()
	if hadPrevious && !previous.CreatedAt.IsZero() {
		created = previous.CreatedAt
	}
	// Persist the new password first so a failed state write never changes Gate.
	if err := s.state.Set(n.cfg.ID, name, storedUser{Password: input.Password, CreatedAt: created}); err != nil {
		writeError(w, http.StatusInternalServerError, "user state could not be saved")
		return
	}
	restoreState := func() error {
		if hadPrevious {
			return s.state.Set(n.cfg.ID, name, previous)
		}
		return s.state.Delete(n.cfg.ID, name)
	}
	ctx, cancel := s.timeoutContext(r)
	err = n.gate.ResetMieruPassword(ctx, name, input.Password)
	cancel()
	if err != nil {
		if restoreErr := restoreState(); restoreErr != nil {
			writeDetailedError(w, http.StatusInternalServerError, "password reset failed and state rollback failed", map[string]string{
				"code": gateCode(err), "message": gateMessage(err),
			})
			return
		}
		writeGateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "node_id": n.cfg.ID, "protocol": "mieru", "updated": true})
}
