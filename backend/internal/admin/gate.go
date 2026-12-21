// Package admin provides the minimal launch control plane over existing
// avari-server-gate nodes.
package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// GateError is a sanitized error returned by a Gate node.
type GateError struct {
	Status  int
	Code    string
	Message string
}

func (e *GateError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("gate %s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("gate status %d: %s", e.Status, e.Message)
}

func gateCode(err error) string {
	var ge *GateError
	if errors.As(err, &ge) {
		if ge.Code != "" {
			return ge.Code
		}
		return fmt.Sprintf("gate_status_%d", ge.Status)
	}
	return "gate_unavailable"
}

func gateMessage(err error) string {
	var ge *GateError
	if errors.As(err, &ge) {
		if ge.Message != "" {
			return ge.Message
		}
		return http.StatusText(ge.Status)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "gate request timed out"
	}
	return "gate request failed"
}

// GateClient calls the local HTTP API of one avari-server-gate node.
type GateClient struct {
	base      string
	tokenFile string
	http      *http.Client
}

func NewGateClient(rawURL, tokenFile string) (*GateClient, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(rawURL), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("invalid gate URL")
	}
	if strings.HasSuffix(u.Path, "/v1") {
		u.Path = strings.TrimSuffix(u.Path, "/v1")
		u.RawPath = ""
	}
	if tokenFile == "" {
		return nil, errors.New("gate token file required")
	}
	return &GateClient{
		base:      strings.TrimRight(u.String(), "/"),
		tokenFile: tokenFile,
		http:      &http.Client{Timeout: 15 * time.Second},
	}, nil
}

func (g *GateClient) token() (string, error) {
	raw, err := os.ReadFile(g.tokenFile)
	if err != nil {
		return "", errors.New("gate token file unavailable")
	}
	token := strings.TrimSpace(string(raw))
	if token == "" || len(token) > 4096 {
		return "", errors.New("gate token file invalid")
	}
	return token, nil
}

func (g *GateClient) do(ctx context.Context, method, path string, in, out any) error {
	token, err := g.token()
	if err != nil {
		return err
	}
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.base+"/v1/"+strings.TrimLeft(path, "/"), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		ge := &GateError{Status: resp.StatusCode}
		var payload struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &payload)
		ge.Code, ge.Message = payload.Code, payload.Message
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			ge.Code, ge.Message = "UNAUTHORIZED", "gate authorization failed"
		}
		if len(ge.Message) > 300 {
			ge.Message = ge.Message[:300]
		}
		if ge.Message == "" {
			ge.Message = http.StatusText(resp.StatusCode)
		}
		return ge
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.New("invalid gate response")
	}
	return nil
}

type Capabilities struct {
	AWGDirectClients  int `json:"awg_direct_clients"`
	Cascade           int `json:"cascade"`
	HysteriaHTTPAuth  int `json:"hysteria_http_auth"`
	VlessClients      int `json:"vless_clients"`
	VlessEmptyClients int `json:"vless_empty_clients"`
}

type GateStatus struct {
	Os struct {
		Arch     string  `json:"arch"`
		Name     string  `json:"name"`
		PublicIP *string `json:"public_ip,omitempty"`
		Systemd  bool    `json:"systemd"`
		Version  string  `json:"version"`
	} `json:"os"`
	AvariServerGate struct {
		Version       string `json:"version"`
		Commit        string `json:"commit,omitempty"`
		UptimeSeconds int64  `json:"uptime_seconds"`
	} `json:"avari_server_gate"`
	Mita struct {
		Installed     bool    `json:"installed"`
		Version       *string `json:"version,omitempty"`
		SystemdActive bool    `json:"systemd_active"`
		ProxyRunning  bool    `json:"proxy_running"`
		DaemonRunning bool    `json:"daemon_running"`
		Port          *int    `json:"port,omitempty"`
		UsersCount    *int    `json:"users_count,omitempty"`
	} `json:"mita"`
	Hysteria struct {
		Installed     bool   `json:"installed"`
		Version       string `json:"version,omitempty"`
		SystemdActive bool   `json:"systemd_active"`
		Port          int    `json:"port"`
		HasCert       bool   `json:"has_cert"`
		Configured    bool   `json:"configured"`
		MasqueradeURL string `json:"masquerade_url,omitempty"`
	} `json:"hysteria"`
	Amneziawg struct {
		Installed     bool     `json:"installed"`
		SystemdActive bool     `json:"systemd_active"`
		Interface     string   `json:"interface"`
		Port          int      `json:"port"`
		Protocol      string   `json:"protocol"`
		PeersObserved bool     `json:"peers_observed"`
		ClientsCount  int      `json:"clients_count"`
		Clients       []string `json:"clients"`
		InstallPhase  string   `json:"install_phase"`
		InstallMsg    string   `json:"install_message"`
		RebootNeeded  bool     `json:"reboot_required"`
		Resume        bool     `json:"resume_available"`
		NextAction    string   `json:"next_action"`
	} `json:"amneziawg"`
	Vless struct {
		BinaryPath    string `json:"binary_path"`
		Installed     bool   `json:"installed"`
		SystemdActive bool   `json:"systemd_active"`
		Version       string `json:"version"`
		Port          int    `json:"port"`
		SNI           string `json:"sni"`
		Configured    bool   `json:"configured"`
		PublicKey     string `json:"public_key"`
	} `json:"vless"`
}

func (s GateStatus) installedProtocols() []string {
	var out []string
	if s.Mita.Installed {
		out = append(out, "mieru")
	}
	if s.Hysteria.Installed && s.Hysteria.Configured {
		out = append(out, "hy2")
	}
	if s.Amneziawg.Installed {
		out = append(out, "awg")
	}
	if s.Vless.Installed && s.Vless.Configured {
		out = append(out, "vless")
	}
	return out
}

func (g *GateClient) Status(ctx context.Context) (GateStatus, error) {
	var status GateStatus
	err := g.do(ctx, http.MethodGet, "status", nil, &status)
	return status, err
}

func (g *GateClient) Capabilities(ctx context.Context) (Capabilities, error) {
	var caps Capabilities
	err := g.do(ctx, http.MethodGet, "capabilities", nil, &caps)
	return caps, err
}

func (g *GateClient) ListCascades(ctx context.Context) (json.RawMessage, error) {
	var raw json.RawMessage
	err := g.do(ctx, http.MethodGet, "cascades", nil, &raw)
	return raw, err
}

func (g *GateClient) ListMieruUsers(ctx context.Context) ([]string, error) {
	var payload struct {
		Users []struct {
			Name string `json:"name"`
		} `json:"users"`
	}
	if err := g.do(ctx, http.MethodGet, "users", nil, &payload); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(payload.Users))
	for _, user := range payload.Users {
		if user.Name != "" {
			names = append(names, user.Name)
		}
	}
	return names, nil
}

func (g *GateClient) AddMieruUser(ctx context.Context, name, password string) error {
	return g.do(ctx, http.MethodPost, "users", map[string]string{"name": name, "password": password}, nil)
}

func (g *GateClient) DeleteMieruUser(ctx context.Context, name string) error {
	return g.do(ctx, http.MethodDelete, "users/"+url.PathEscape(name), nil, nil)
}

func (g *GateClient) ListAWGClients(ctx context.Context) ([]string, error) {
	var payload struct {
		Clients []string `json:"clients"`
	}
	if err := g.do(ctx, http.MethodGet, "amneziawg/clients", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Clients, nil
}

func (g *GateClient) AddAWGClient(ctx context.Context, name string) error {
	return g.do(ctx, http.MethodPost, "amneziawg/clients", map[string]string{"name": name}, nil)
}

func (g *GateClient) DeleteAWGClient(ctx context.Context, name string) error {
	return g.do(ctx, http.MethodDelete, "amneziawg/clients/"+url.PathEscape(name), nil, nil)
}

func (g *GateClient) ListVlessClients(ctx context.Context) ([]string, error) {
	var payload struct {
		Clients []string `json:"clients"`
	}
	if err := g.do(ctx, http.MethodGet, "vless/clients", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Clients, nil
}

func (g *GateClient) AddVlessClient(ctx context.Context, name string) error {
	return g.do(ctx, http.MethodPost, "vless/clients", map[string]string{"name": name}, nil)
}

func (g *GateClient) DeleteVlessClient(ctx context.Context, name string) error {
	return g.do(ctx, http.MethodDelete, "vless/clients/"+url.PathEscape(name), nil, nil)
}

func (g *GateClient) ExportBundle(ctx context.Context, username, password, serverHost string) (json.RawMessage, error) {
	payload := map[string]any{"username": username, "password": password}
	if serverHost != "" {
		payload["server_host"] = serverHost
	}
	var raw json.RawMessage
	if err := g.do(ctx, http.MethodPost, "profiles/export-bundle", payload, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (g *GateClient) ResetMieruPassword(ctx context.Context, name, password string) error {
	return g.do(ctx, http.MethodPatch, "users/"+url.PathEscape(name), map[string]string{"password": password}, nil)
}

func (g *GateClient) ControlService(ctx context.Context, protocol, action string) (json.RawMessage, error) {
	path := ""
	switch protocol {
	case "mieru":
		path = "service"
	case "hy2":
		path = "hysteria/service"
	case "awg":
		path = "amneziawg/service"
	case "vless":
		path = "vless/service"
	default:
		return nil, errors.New("unsupported protocol")
	}
	var raw json.RawMessage
	if err := g.do(ctx, http.MethodPost, path, map[string]string{"action": action}, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (g *GateClient) CascadeAction(ctx context.Context, protocol, action string, body json.RawMessage) (json.RawMessage, error) {
	method := http.MethodPost
	path := "cascades/" + url.PathEscape(protocol)
	switch action {
	case "apply":
		method = http.MethodPut
	case "switch", "block", "refresh":
		path += "/" + action
	default:
		return nil, errors.New("unsupported cascade action")
	}
	var raw json.RawMessage
	if err := g.do(ctx, method, path, body, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}
