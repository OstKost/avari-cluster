package xraytest

import (
	"context"
	"io"
	"net"
	"syscall"
	"testing"
)

func TestPeerClosed(t *testing.T) {
	for _, e := range []error{nil, context.DeadlineExceeded, net.ErrClosed, io.ErrUnexpectedEOF, syscall.ECONNREFUSED} {
		if PeerClosed(e) {
			t.Fatalf("inconclusive result accepted: %v", e)
		}
	}
	for _, e := range []error{io.EOF, &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}} {
		if !PeerClosed(e) {
			t.Fatal("missing peer closure")
		}
	}
}
