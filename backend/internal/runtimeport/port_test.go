package runtimeport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type reply func(http.ResponseWriter)

func (f reply) RoundTrip(*http.Request) (*http.Response, error) {
	r := httptest.NewRecorder()
	f(r)
	return r.Result(), nil
}

func TestAmbiguousConflictIsNotTerminal(t *testing.T) {
	for _, markers := range [][]string{nil, {"other"}, {"mutation_id_reuse", "other"}} {
		c := Client{http: &http.Client{Transport: reply(func(w http.ResponseWriter) {
			for _, marker := range markers {
				w.Header().Add("X-Avari-Error", marker)
			}
			w.WriteHeader(http.StatusConflict)
		})}}
		if err := c.Ensure(t.Context(), "op", profiles.Profile{}); err == nil || errors.Is(err, profiles.ErrOperationIDReuse) {
			t.Errorf("markers %v: %v", markers, err)
		}
	}
}

func TestInvalidCapabilities(t *testing.T) {
	for _, body := range []string{`{"version":2,"protocols":["awg"]}`, `{"version":1,"protocols":[]}`, `{"version":1,"protocols":[""]}`} {
		c := Client{http: &http.Client{Transport: reply(func(w http.ResponseWriter) { w.Write([]byte(body)) })}}
		if _, err := c.Capabilities(t.Context()); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestCapabilitiesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewClient(t.TempDir() + "/missing").Capabilities(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cancellation: %v", err)
	}
}
