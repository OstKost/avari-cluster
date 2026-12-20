package main

import (
	"context"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/enfein/mieru/v3/apis/client"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestMieruOwnerVM(t *testing.T) {
	if os.Getenv("AVARI_DISPOSABLE_VM") != "yes" {
		t.Skip("requires disposable Mieru VM")
	}
	runCluster(t, mieruVM)
}

func probeMieru(t *testing.T, data []byte, allowed bool) string {
	t.Helper()
	var p pb.ClientProfile
	if protojson.Unmarshal(data, &p) != nil || p.GetProfileName() != "p" || p.GetUser().GetPassword() == "" {
		t.Fatal("invalid Mieru profile")
	}
	c := client.NewClient()
	if c.Store(&client.ClientConfig{Profile: &p}) != nil || c.Start() != nil {
		t.Fatal("invalid Mieru client config")
	}
	defer c.Stop()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	accepted := make(chan bool, 1)
	go func() {
		conn, e := l.Accept()
		accepted <- e == nil
		if e == nil {
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(4 * time.Second))
			io.Copy(conn, conn)
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	conn, e := c.DialContext(ctx, l.Addr())
	if e == nil {
		defer conn.Close()
	}
	if !allowed {
		l.Close()
		if e == nil || <-accepted {
			t.Fatal("stale credential connected")
		}
		return ""
	}
	if e != nil {
		t.Fatal("valid Mieru dial failed")
	}
	conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, e = conn.Write([]byte("ping")); e != nil {
		t.Fatal(e)
	}
	var buf [4]byte
	if _, e = io.ReadFull(conn, buf[:]); e != nil || string(buf[:]) != "ping" {
		t.Fatal("Mieru echo failed")
	}
	return p.GetUser().GetPassword()
}
