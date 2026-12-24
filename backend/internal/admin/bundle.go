package admin

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"
)

type bundleProfile struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Profile map[string]any `json:"profile"`
}

type bundlePayload struct {
	Version           int             `json:"version"`
	SelectedProfileID string          `json:"selected_profile_id"`
	Profiles          []bundleProfile `json:"profiles"`
	Settings          map[string]any  `json:"settings"`
}

// normalizeBundle fixes Gate exporter quirks so exported direct profiles use
// the operator-facing node domain and trusted TLS.
func normalizeBundle(raw []byte, host string) (json.RawMessage, error) {
	var payload bundlePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, errors.New("invalid gate bundle")
	}
	hostname := host
	if u, err := url.Parse("https://" + host); err == nil && u.Hostname() != "" {
		hostname = u.Hostname()
	}
	domain := hostname != "" && net.ParseIP(hostname) == nil && strings.Contains(hostname, ".")
	for i := range payload.Profiles {
		profile := payload.Profiles[i].Profile
		if profile == nil {
			continue
		}
		protocol, _ := profile["protocol_type"].(string)
		switch protocol {
		case "hysteria2":
			if domain {
				profile["server"] = host
				profile["sni"] = hostname
				profile["insecure"] = false
			}
		case "amnezia_wg":
			if host != "" {
				profile["server"] = host
				if cfg, ok := profile["config_text"].(string); ok {
					profile["config_text"] = rewriteWGEndpoint(cfg, host)
				}
			}
		case "mieru", "vless":
			if host != "" {
				profile["server"] = host
			}
		}
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("invalid gate bundle")
	}
	return out, nil
}

func rewriteWGEndpoint(config, host string) string {
	lines := strings.Split(config, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToLower(trimmed), "endpoint") {
			continue
		}
		left, right, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		addr := strings.TrimSpace(right)
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			continue
		}
		lines[i] = left + "= " + net.JoinHostPort(host, port)
	}
	return strings.Join(lines, "\n")
}
