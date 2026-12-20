package runtimeport

import (
	"net"
	"syscall"
)

// AllowUID checks the kernel credentials of the connecting Node process.
func AllowUID(uid uint32) func(*net.UnixConn) bool {
	return func(peer *net.UnixConn) bool {
		raw, err := peer.SyscallConn()
		if err != nil {
			return false
		}
		allowed := false
		err = raw.Control(func(fd uintptr) {
			cred, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
			allowed = err == nil && cred.Uid == uid
		})
		return err == nil && allowed
	}
}
