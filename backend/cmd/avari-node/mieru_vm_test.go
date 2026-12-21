package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
	"github.com/enfein/mieru/v3/apis/client"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/encoding/protojson"
)

func dialMieru(t *testing.T, data []byte, profileID string, allow bool) net.Conn {
	t.Helper()
	var p pb.ClientProfile
	if protojson.Unmarshal(data, &p) != nil || p.GetProfileName() != profileID || p.GetUser().GetPassword() == "" || len(p.Servers) != 1 || p.Servers[0].GetIpAddress() != "192.0.2.100" || len(p.Servers[0].PortBindings) != 1 || p.Servers[0].PortBindings[0].GetPort() != 24444 || p.Servers[0].PortBindings[0].GetProtocol() != pb.TransportProtocol_TCP {
		t.Fatal("invalid Mieru export")
	}
	cl := client.NewClient()
	if cl.Store(&client.ClientConfig{Profile: &p}) != nil || cl.Start() != nil {
		t.Fatal("Mieru client startup failed")
	}
	t.Cleanup(func() { cl.Stop() })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := cl.DialContext(ctx, &net.TCPAddr{IP: net.IPv4(10, 77, 0, 1), Port: 8081})
	if !allow {
		if conn != nil {
			conn.Close()
		}
		if err == nil {
			t.Fatal("retired credential established a new session")
		}
		return nil
	}
	if err != nil {
		t.Fatalf("Mieru dial failed: %T", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func checkProxySession(t *testing.T, c net.Conn, active bool) {
	t.Helper()
	if err := c.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if !active {
		_, err := c.Read(make([]byte, 1))
		if err == nil {
			t.Fatal("retired session delivered data")
		}
		if n, ok := err.(net.Error); ok && n.Timeout() {
			t.Fatal("retired session not closed")
		}
		return
	}
	if _, err := io.WriteString(c, "ping"); err != nil {
		t.Fatal(err)
	}
	var response [4]byte
	if _, err := io.ReadFull(c, response[:]); err != nil || string(response[:]) != "ping" {
		t.Fatal("proxy echo failed")
	}
}

// TestServiceConnection runs as the synthetic Node UID in the offline guest.
// Reuse the pre-backup client bytes, never a newly issued credential.
func TestServiceConnection(t *testing.T) {
	phase := os.Getenv("AVARI_SERVICE_CONNECTION")
	if phase == "" {
		t.Skip("guest only")
	}
	if os.Geteuid() == 0 || (phase != "save" && phase != "restored" && phase != "revoked" && phase != "lost" && phase != "fresh" && phase != "retired") {
		t.Fatal("invalid probe")
	}
	port := runtimeport.NewClient("/run/avari-runtime/runtime.sock")
	want := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "mieru", Version: 1}
	file := "client.json"
	switch phase {
	case "lost", "retired":
		want.ID = "lost"
		file = "lost-client.json"
	case "fresh":
		want.ID = "fresh"
		want.OwnerID = "c"
		file = "fresh-client.json"
	}
	revoked := phase == "revoked" || phase == "retired"
	current, err := port.Export(t.Context(), want)
	if revoked {
		if err == nil || len(current) != 0 {
			t.Fatal("export after revoke")
		}
		want.Version = 2
		want.Revoked = true
	} else if err != nil {
		t.Fatal("missing export")
	}
	actual, err := port.Observe(t.Context(), want.ID)
	if err != nil || (phase == "retired" && actual != nil) || (phase != "retired" && (actual == nil || *actual != want)) {
		t.Fatal("unexpected generation")
	}
	if phase == "save" || phase == "lost" || phase == "fresh" {
		f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(current); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(file)
	if err != nil || (!revoked && !bytes.Equal(data, current)) {
		t.Fatal("credential changed")
	}
	var p pb.ClientProfile
	if protojson.Unmarshal(data, &p) != nil || p.GetProfileName() != want.ID || len(p.Servers) != 1 || p.Servers[0].GetIpAddress() != "127.0.0.1" || len(p.Servers[0].PortBindings) != 1 || p.Servers[0].PortBindings[0].GetPort() != 24445 {
		t.Fatal("unexpected endpoint")
	}
	if phase == "fresh" {
		old, e := os.ReadFile("lost-client.json")
		var previous pb.ClientProfile
		if e != nil || protojson.Unmarshal(old, &previous) != nil || p.GetUser().GetPassword() == "" || p.GetUser().GetPassword() == previous.GetUser().GetPassword() {
			t.Fatal("credential not renewed")
		}
	}
	echo, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	cl := client.NewClient()
	if cl.Store(&client.ClientConfig{Profile: &p}) != nil || cl.Start() != nil {
		t.Fatal("Mieru startup")
	}
	defer cl.Stop()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	conn, err := cl.DialContext(ctx, echo.Addr())
	if conn != nil {
		defer conn.Close()
	}
	if revoked {
		if err == nil {
			t.Fatal("retired credential connected")
		}
		if e := echo.SetDeadline(time.Now().Add(time.Second)); e != nil {
			t.Fatal(e)
		}
		accepted, e := echo.Accept()
		if accepted != nil {
			accepted.Close()
		}
		if n, ok := e.(net.Error); !ok || !n.Timeout() {
			t.Fatal("unexpected target connection")
		}
		return
	}
	if err != nil {
		t.Fatal("connection failed")
	}
	if err = echo.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	go func() {
		c, e := echo.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(4 * time.Second))
		io.CopyN(c, c, 4)
	}()
	checkProxySession(t, conn, true)
}
