package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type collectorProbeStatus struct {
	ProbeID      string                 `json:"probe_id"`
	NodeID       string                 `json:"node_id"`
	Point        string                 `json:"point"`
	Status       string                 `json:"status"`
	Freshness    string                 `json:"freshness"`
	LastSeen     *time.Time             `json:"last_seen"`
	LastObserved *time.Time             `json:"last_observed"`
	Checks       []collectorCheckStatus `json:"checks"`
}

type collectorCheckStatus struct {
	Point      string     `json:"point"`
	CheckType  string     `json:"type"`
	Target     string     `json:"target"`
	Status     string     `json:"status"`
	Freshness  string     `json:"freshness"`
	LastKnown  string     `json:"last_known_status"`
	ObservedAt *time.Time `json:"observed_at"`
	LatencyMS  *int64     `json:"latency_ms"`
	Detail     string     `json:"detail"`
}

type collectorConnectivityCell struct {
	Point      string     `json:"point"`
	CheckType  string     `json:"type"`
	Target     string     `json:"target"`
	Status     string     `json:"status"`
	Freshness  string     `json:"freshness"`
	ObservedAt *time.Time `json:"observed_at"`
}

func (c *ClientAPI) collectorGet(ctx context.Context, path string, out any) error {
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	base := strings.TrimRight(c.CollectorURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return fmt.Errorf("collector request: %w", err)
	}
	if c.CollectorToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.CollectorToken)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("collector unavailable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("collector returned HTTP %d", resp.StatusCode)
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, 1<<20))
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("collector invalid response: %w", err)
	}
	return nil
}

func monitoringResult(status, freshness string) string {
	if freshness == "Stale" || status == "Stale" {
		return "stale"
	}
	switch status {
	case "Up", "Degraded":
		return "ok"
	case "Down":
		return "failed"
	default:
		return "unknown"
	}
}

func monitoringSource(point string) string {
	switch strings.ToLower(point) {
	case "local":
		return "Local"
	case "remote":
		return "Remote"
	default:
		return "External"
	}
}

// MonitoringOverview exposes the safe Collector-backed overview projection
// for adapters such as the MCP check_servers tool. The Collector token is
// never part of the result.
func (c *ClientAPI) MonitoringOverview(ctx context.Context) map[string]any {
	return c.monitoringOverview(ctx)
}

func (c *ClientAPI) monitoringOverview(ctx context.Context) map[string]any {
	now := c.now().UTC()
	overview := map[string]any{
		"collected_at":        now.Format(time.RFC3339),
		"stale":               true,
		"partial":             true,
		"collector_available": false,
		"collector_error":     "Collector is not configured",
		"sources":             []any{},
		"zones":               []any{},
	}
	if strings.TrimSpace(c.CollectorURL) == "" {
		return overview
	}
	callCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var status struct {
		Probes []collectorProbeStatus `json:"probes"`
	}
	if err := c.collectorGet(callCtx, "/api/v1/monitoring/status", &status); err != nil {
		overview["collector_error"] = err.Error()
		return overview
	}
	var connectivity struct {
		Cells []collectorConnectivityCell `json:"cells"`
	}
	if err := c.collectorGet(callCtx, "/api/v1/monitoring/connectivity", &connectivity); err != nil {
		overview["collector_error"] = err.Error()
		return overview
	}
	sources := make([]map[string]any, 0, len(status.Probes))
	critical, warning, healthy := []map[string]any{}, []map[string]any{}, []map[string]any{}
	stale, partial := false, false
	addCheck := func(check map[string]any) {
		switch check["result"] {
		case "ok":
			healthy = append(healthy, check)
		case "failed":
			critical = append(critical, check)
			partial = true
		default:
			warning = append(warning, check)
			partial = true
		}
	}
	for _, probe := range status.Probes {
		sourceStatus := "ok"
		sourceError := ""
		if probe.Status != "Up" && probe.Status != "Degraded" {
			sourceStatus = "unavailable"
			sourceError = "probe status " + probe.Status
			partial = true
		}
		if probe.Freshness == "Stale" {
			stale = true
			partial = true
		}
		source := map[string]any{
			"id": probe.ProbeID, "name": probe.ProbeID, "status": sourceStatus,
		}
		if probe.Point != "" {
			source["name"] = probe.Point + " · " + probe.ProbeID
		}
		at := probe.LastObserved
		if at == nil {
			at = probe.LastSeen
		}
		if at != nil {
			source["at"] = at.UTC().Format(time.RFC3339)
		}
		if sourceError != "" {
			source["error"] = sourceError
		}
		sources = append(sources, source)
		for _, check := range probe.Checks {
			// Gap markers are historical queue-drop records, not live checks;
			// they must not keep the overview permanently stale.
			if check.CheckType == "gap" {
				continue
			}
			observed := check.ObservedAt
			if observed == nil {
				observed = at
			}
			atText := now.Format(time.RFC3339)
			freshnessSeconds := int64(0)
			if observed != nil {
				atText = observed.UTC().Format(time.RFC3339)
				if seconds := int64(now.Sub(*observed).Seconds()); seconds > 0 {
					freshnessSeconds = seconds
				}
			}
			result := monitoringResult(check.Status, check.Freshness)
			if result == "stale" {
				stale = true
			}
			entry := map[string]any{
				"id":                probe.ProbeID + ":" + check.Point + ":" + check.CheckType + ":" + check.Target,
				"source":            monitoringSource(check.Point),
				"kind":              check.CheckType,
				"target":            check.Target,
				"path":              check.Point,
				"result":            result,
				"at":                atText,
				"freshness_seconds": freshnessSeconds,
			}
			if check.Detail != "" {
				entry["detail"] = check.Detail
			}
			addCheck(entry)
		}
	}
	if len(healthy)+len(warning)+len(critical) == 0 {
		for _, cell := range connectivity.Cells {
			atText := now.Format(time.RFC3339)
			freshnessSeconds := int64(0)
			if cell.ObservedAt != nil {
				atText = cell.ObservedAt.UTC().Format(time.RFC3339)
				if seconds := int64(now.Sub(*cell.ObservedAt).Seconds()); seconds > 0 {
					freshnessSeconds = seconds
				}
			}
			result := monitoringResult(cell.Status, cell.Freshness)
			if result == "stale" {
				stale = true
			}
			addCheck(map[string]any{
				"id":                "connectivity:" + cell.Point + ":" + cell.CheckType + ":" + cell.Target,
				"source":            "Datapath",
				"kind":              cell.CheckType,
				"target":            cell.Target,
				"path":              cell.Point,
				"result":            result,
				"at":                atText,
				"freshness_seconds": freshnessSeconds,
			})
		}
	}
	overview["stale"] = stale
	overview["partial"] = partial
	overview["collector_available"] = true
	overview["collector_error"] = nil
	overview["sources"] = sources
	overview["zones"] = []map[string]any{
		{"id": "critical", "title": "Критические", "checks": critical},
		{"id": "warning", "title": "Предупреждения", "checks": warning},
		{"id": "healthy", "title": "Норма", "checks": healthy},
	}
	return overview
}
