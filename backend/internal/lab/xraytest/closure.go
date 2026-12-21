package xraytest

import (
	"errors"
	"io"
	"syscall"
)

// PeerClosed distinguishes stream termination from a probe timeout or local failure.
// A separate live control is still required to rule out a service outage.
func PeerClosed(err error) bool { return errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET) }
