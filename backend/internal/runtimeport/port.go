// Package runtimeport implements the local v1 Ensure and Observe contract.
package runtimeport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
)

const prefix = "/runtime/v1/"

type mutation struct {
	ID      string           `json:"operation_id"`
	Profile profiles.Profile `json:"profile"`
}
type query struct {
	ID string `json:"profile_id"`
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	return decodeLimited(w, r, target, 16384)
}

func decodeLimited(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type exporter interface {
	Export(context.Context, profiles.Profile) ([]byte, error)
}

// NewServer accepts requests only from Unix peers approved at connection time.
func NewServer(gate runtime.Gate, allow func(*net.UnixConn) bool) *http.Server {
	return newServer(gate, allow, false)
}

// NewObserverServer exposes only non-secret status to the local operator.
func NewObserverServer(gate runtime.Gate, allow func(*net.UnixConn) bool) *http.Server {
	return newServer(gate, allow, true)
}

func newServer(gate runtime.Gate, allow func(*net.UnixConn) bool, observer bool) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+prefix+"capabilities", func(w http.ResponseWriter, r *http.Request) {
		if !decode(w, r, &struct{}{}) {
			return
		}
		provider, ok := gate.(interface{ Protocols() []string })
		if !ok {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, canExport := gate.(exporter)
		_, canCascade := gate.(cascadeGate)
		if checker, ok := gate.(interface{ CascadeAvailable() bool }); ok && !checker.CascadeAvailable() {
			canCascade = false
		}
		json.NewEncoder(w).Encode(Capabilities{Version: 1, Protocols: provider.Protocols(), Export: canExport && !observer, Cascade: canCascade && !observer})
	})
	mux.HandleFunc("POST "+prefix+"profile-count", func(w http.ResponseWriter, r *http.Request) {
		if !decode(w, r, &struct{}{}) {
			return
		}
		provider, ok := gate.(interface {
			ProfileCount(context.Context) (int64, error)
		})
		if !ok {
			w.WriteHeader(503)
			return
		}
		n, err := provider.ProfileCount(r.Context())
		if err != nil || n < 0 {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(n)
	})
	mux.HandleFunc("POST "+prefix+"ensure", func(w http.ResponseWriter, r *http.Request) {
		var m mutation
		if !decode(w, r, &m) {
			return
		}
		if m.ID == "" || m.Profile.ID == "" || m.Profile.OwnerID == "" || m.Profile.Protocol == "" || m.Profile.Version == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := gate.Ensure(r.Context(), m.ID, m.Profile); err != nil {
			if errors.Is(err, profiles.ErrOperationIDReuse) {
				w.Header().Set("X-Avari-Error", "mutation_id_reuse")
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST "+prefix+"observe", func(w http.ResponseWriter, r *http.Request) {
		var q query
		if !decode(w, r, &q) {
			return
		}
		if q.ID == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		actual, err := gate.Observe(r.Context(), q.ID)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(actual)
	})
	mux.HandleFunc("POST "+prefix+"export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var expected profiles.Profile
		if !decode(w, r, &expected) {
			return
		}
		exporter, ok := gate.(exporter)
		if !ok || !expected.ValidConfirmed() || expected.Revoked || expected.Blocked {
			w.WriteHeader(503)
			return
		}
		data, err := exporter.Export(r.Context(), expected)
		if err != nil || len(data) == 0 || len(data) > 12000 {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(data)
	})
	if cg, ok := gate.(cascadeGate); ok {
		mux.HandleFunc("POST "+prefix+"cascade/apply", func(w http.ResponseWriter, r *http.Request) {
			var cfg cascade.Config
			if !decodeLimited(w, r, &cfg, 64<<10) {
				return
			}
			if cfg.Validate() != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			err := cg.ApplyCascade(r.Context(), cfg.OperationID, cfg)
			if err != nil {
				marker := ""
				switch {
				case errors.Is(err, cascade.ErrOperationConflict):
					marker = "mutation_id_reuse"
				case errors.Is(err, cascade.ErrStaleVersion):
					marker = "stale_version"
				case errors.Is(err, cascade.ErrVersionConflict):
					marker = "version_conflict"
				case errors.Is(err, cascade.ErrInvalid):
					w.WriteHeader(http.StatusBadRequest)
					return
				case errors.Is(err, cascade.ErrUnhealthyExit):
					marker = "unhealthy_exit"
				case errors.Is(err, cascade.ErrUnconfirmed):
					marker = "unconfirmed"
				}
				if marker != "" {
					w.Header().Set("X-Avari-Error", marker)
					w.WriteHeader(http.StatusConflict)
					return
				}
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("POST "+prefix+"cascade/observe", func(w http.ResponseWriter, r *http.Request) {
			var q struct {
				CascadeID string `json:"cascade_id"`
			}
			if !decodeLimited(w, r, &q, 16384) || q.CascadeID == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			obs, err := cg.ObserveCascade(r.Context(), q.CascadeID)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(obs)
		})
	}
	type approved struct{}
	return &http.Server{
		ReadTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			peer, ok := c.(*net.UnixConn)
			return context.WithValue(ctx, approved{}, ok && allow != nil && allow(peer))
		},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Context().Value(approved{}) != true {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if observer && (r.Method != http.MethodPost || (r.URL.Path != prefix+"observe" && r.URL.Path != prefix+"capabilities")) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			mux.ServeHTTP(w, r)
		}),
	}
}

type Client struct{ http *http.Client }

func NewClient(path string) *Client {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}
	return &Client{http: &http.Client{Transport: transport, Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *Client) call(ctx context.Context, method string, body any, expected int, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://runtime"+prefix+method, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	markers := resp.Header.Values("X-Avari-Error")
	if method == "ensure" && resp.StatusCode == http.StatusConflict && len(markers) == 1 && markers[0] == "mutation_id_reuse" {
		return profiles.ErrOperationIDReuse
	}
	if resp.StatusCode != expected {
		return fmt.Errorf("runtime v1 %s: %d %s", method, resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	if out == nil {
		return nil
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, 16385))
	if err != nil {
		return err
	}
	if len(data) > 16384 {
		return errors.New("runtime response exceeds limit")
	}
	return json.Unmarshal(data, out)
}

func (c *Client) Ensure(ctx context.Context, id string, p profiles.Profile) error {
	return c.call(ctx, "ensure", mutation{id, p}, http.StatusNoContent, nil)
}
func (c *Client) Observe(ctx context.Context, id string) (*profiles.Profile, error) {
	var actual *profiles.Profile
	err := c.call(ctx, "observe", query{id}, http.StatusOK, &actual)
	return actual, err
}

// Capabilities describes the adapter contract, independently of live health.
type Capabilities struct {
	Version   int      `json:"version"`
	Protocols []string `json:"protocols"`
	Export    bool     `json:"export"`
	Cascade   bool     `json:"cascade,omitempty"`
}

func (c *Client) Capabilities(ctx context.Context) (Capabilities, error) {
	var caps Capabilities
	if err := c.call(ctx, "capabilities", struct{}{}, http.StatusOK, &caps); err != nil {
		return Capabilities{}, err
	}
	if caps.Version != 1 || len(caps.Protocols) == 0 {
		return Capabilities{}, errors.New("incompatible runtime")
	}
	for _, protocol := range caps.Protocols {
		if protocol == "" {
			return Capabilities{}, errors.New("empty runtime protocol")
		}
	}
	return caps, nil
}

func (c *Client) Export(ctx context.Context, p profiles.Profile) ([]byte, error) {
	var data []byte
	if err := c.call(ctx, "export", p, http.StatusOK, &data); err != nil || len(data) == 0 || len(data) > 12000 {
		return nil, errors.New("runtime export unavailable")
	}
	return data, nil
}

func (c *Client) ProfileCount(ctx context.Context) (int64, error) {
	var n *int64
	if err := c.call(ctx, "profile-count", struct{}{}, http.StatusOK, &n); err != nil {
		return 0, err
	}
	if n == nil || *n < 0 {
		return 0, errors.New("invalid profile count")
	}
	return *n, nil
}
