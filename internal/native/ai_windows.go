package native

import (
	"net"
	"os"
	"syscall"
)

func aiListenConfig() net.ListenConfig {
	return net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		// Prevent a second process from sharing the fixed PAC endpoint.
		const exclusive = ^syscall.SO_REUSEADDR // SO_EXCLUSIVEADDRUSE
		var optErr error
		if err := raw.Control(func(fd uintptr) {
			optErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, exclusive, 1)
		}); err != nil {
			return err
		}
		return os.NewSyscallError("setsockopt", optErr)
	}}
}
