package main

import (
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// relay cuts encrypted peer traffic without touching operator HTTPS or Gate.
// Cutting the link also tears down established HTTP/2 connections.
type relay struct {
	net.Listener
	target  string
	mu      sync.Mutex
	blocked bool
	conns   map[net.Conn]bool
	wg      sync.WaitGroup
}

func newRelay(t *testing.T, target string) *relay {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	r := &relay{Listener: l, target: target, conns: map[net.Conn]bool{}}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			r.wg.Add(1)
			go r.forward(c)
		}
	}()
	t.Cleanup(func() { l.Close(); r.cut(true); r.wg.Wait() })
	return r
}
func (r *relay) cut(blocked bool) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.blocked = blocked
	if blocked {
		for c := range r.conns {
			c.Close()
		}
	}
	return len(r.conns)
}
func (r *relay) forward(client net.Conn) {
	defer r.wg.Done()
	defer client.Close()
	r.mu.Lock()
	if r.blocked {
		r.mu.Unlock()
		return
	}
	server, e := net.DialTimeout("tcp", r.target, time.Second)
	if e != nil {
		r.mu.Unlock()
		return
	}
	r.conns[client] = true
	r.conns[server] = true
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(r.conns, client); delete(r.conns, server); r.mu.Unlock() }()
	done := make(chan struct{})
	go func() { io.Copy(server, client); server.Close(); client.Close(); close(done) }()
	io.Copy(client, server)
	client.Close()
	server.Close()
	<-done
}
