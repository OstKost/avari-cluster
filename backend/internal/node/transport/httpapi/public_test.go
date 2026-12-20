package httpapi

import (
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"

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
	db, err := storage.Open(t.TempDir() + "/node.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reg := NewDirectory("lab", pub, db)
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

func TestDirectoryRestart(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/node.db"
	open := func() (*PublicDirectory, *storage.Store) {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return NewDirectory("lab", pub, db), db
	}
	reg, db := open()
	publish := func(version uint64, id string) error {
		d := Directory{Cluster: "lab", Version: version, Expires: 4102444800, Nodes: []Endpoint{{ID: id, URL: "https://a.example"}}}
		b, _ := json.Marshal(d)
		return reg.Publish(d, ed25519.Sign(priv, append([]byte("avari.discovery.v1\x00"), b...)))
	}
	if err := publish(2, "a"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reg, db = open()
	if publish(1, "a") == nil {
		t.Fatal("rollback after restart")
	}
	if publish(2, "b") == nil {
		t.Fatal("fork after restart")
	}
	if err := publish(2, "a"); err != nil {
		t.Fatal(err)
	}
	if err := publish(^uint64(0), "b"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reg, db = open()
	if publish(3, "a") == nil {
		t.Fatal("rollback from max version")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if publish(^uint64(0), "b") == nil || len(reg.body) != 0 {
		t.Fatal("served uncommitted registry")
	}
}
