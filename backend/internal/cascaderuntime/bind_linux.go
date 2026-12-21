//go:build linux

package cascaderuntime

import (
	"syscall"

	"golang.org/x/sys/unix"
)

func bindToDevice(iface string, mark int) func(string, string, syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) {
			if iface != "" {
				if err := unix.SetsockoptString(int(fd), unix.SOL_SOCKET, unix.SO_BINDTODEVICE, iface); err != nil {
					serr = err
					return
				}
			}
			if mark != 0 {
				if err := unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_MARK, mark); err != nil {
					serr = err
				}
			}
		}); err != nil {
			return err
		}
		return serr
	}
}
