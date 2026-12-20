package runtime_test

import (
	"os"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
)

func TestRuntimePeerUID(t *testing.T) {
	gate := &fakeGate{actual: map[string]profiles.Profile{}}
	uid := uint32(os.Geteuid())
	for _, candidate := range []uint32{uid, uid + 1} {
		client := runtimeport.NewClient(serveGate(t, gate, runtimeport.AllowUID(candidate)))
		_, err := client.Observe(t.Context(), "demo")
		if (err == nil) != (uid == candidate) {
			t.Fatalf("unexpected result for uid %d: %v", candidate, err)
		}
	}
}
