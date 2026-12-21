//go:build !linux

package cascaderuntime

import (
	"errors"
	"syscall"
)

func bindToDevice(iface string, mark int) func(string, string, syscall.RawConn) error {
	return func(_, _ string, _ syscall.RawConn) error {
		if iface != "" || mark != 0 {
			return errors.New("interface-bound probes require Linux")
		}
		return nil
	}
}
