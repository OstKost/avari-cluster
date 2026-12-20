package httpapi

import (
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPublicRegistry(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(100, 0)
	d := Directory{Cluster: "lab", Version: 1, Expires: 101, Nodes: []Endpoint{{ID: "a", URL: "https://a.example"}}}
	sign := func() []byte {
		b, _ := json.Marshal(d)
		return ed25519.Sign(priv, append([]byte("avari.discovery.v1\x00"), b...))
	}
	mux := http.NewServeMux()
	reg := NewDirectory("lab", pub)
	reg.now = func() time.Time { return now }
	reg.Register(mux, "a")
	check := func(path string, status int) string {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/"+path, nil))
		if w.Code != status {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	check("discovery", 503)
	if got := check("node", 200); got != "{\"node_id\":\"a\"}\n" {
		t.Fatal(got)
	}
	sig := sign()
	if err := reg.Publish(d, sig); err != nil {
		t.Fatal(err)
	}
	original := check("discovery", 200)
	d.Version++
	if reg.Publish(d, sig) == nil {
		t.Fatal("tamper")
	}
	d.Nodes[0].URL = "http://a.example"
	if reg.Publish(d, sign()) == nil {
		t.Fatal("insecure endpoint")
	}
	d.Nodes[0].URL = "https://b.example"
	d.Version--
	if reg.Publish(d, sign()) == nil {
		t.Fatal("fork")
	}
	if original != check("discovery", 200) {
		t.Fatal("mutated directory")
	}
	now = time.Unix(101, 0)
	check("discovery", 503)
}
