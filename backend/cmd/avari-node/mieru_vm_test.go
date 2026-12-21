package main

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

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
