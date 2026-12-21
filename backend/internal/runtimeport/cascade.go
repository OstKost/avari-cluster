package runtimeport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
)

type cascadeGate interface {
	ApplyCascade(context.Context, string, cascade.Config) error
	ObserveCascade(context.Context, string) (*cascade.Observation, error)
}

func (c *Client) cascadeCall(ctx context.Context, method string, body any, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://runtime"+prefix+"cascade/"+method, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusConflict {
		markers := resp.Header.Values("X-Avari-Error")
		if len(markers) == 1 {
			switch markers[0] {
			case "mutation_id_reuse":
				return cascade.ErrOperationConflict
			case "stale_version":
				return cascade.ErrStaleVersion
			case "version_conflict":
				return cascade.ErrVersionConflict
			case "unhealthy_exit":
				return cascade.ErrUnhealthyExit
			case "unconfirmed":
				return cascade.ErrUnconfirmed
			}
		}
		return fmt.Errorf("runtime cascade %s: 409 %s", method, http.StatusText(resp.StatusCode))
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("runtime cascade %s: %d %s", method, resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	if out == nil {
		return nil
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 {
		return errors.New("runtime cascade response exceeds limit")
	}
	return json.Unmarshal(data, out)
}

// ApplyCascade sends a versioned cascade configuration to the local runtime.
func (c *Client) ApplyCascade(ctx context.Context, cfg cascade.Config) error {
	if cfg.Validate() != nil {
		return cascade.ErrInvalid
	}
	return c.cascadeCall(ctx, "apply", cfg, nil)
}

// ObserveCascade reads the confirmed runtime state without secrets.
func (c *Client) ObserveCascade(ctx context.Context, cascadeID string) (*cascade.Observation, error) {
	if cascadeID == "" {
		return nil, cascade.ErrInvalid
	}
	var obs *cascade.Observation
	if err := c.cascadeCall(ctx, "observe", struct {
		CascadeID string `json:"cascade_id"`
	}{cascadeID}, &obs); err != nil {
		return nil, err
	}
	return obs, nil
}
