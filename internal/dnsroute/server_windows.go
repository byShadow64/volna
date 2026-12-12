package dnsroute

import (
	"net"
	"os"
	"syscall"
)

func dnsListenConfig() net.ListenConfig {
	return net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		// Winsock defines SO_EXCLUSIVEADDRUSE as ~SO_REUSEADDR. Set it before
		// bind on both sockets so another listener cannot share our endpoint.
		const exclusive = ^syscall.SO_REUSEADDR
		var optErr error
		if err := raw.Control(func(fd uintptr) {
			optErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, exclusive, 1)
		}); err != nil {
			return err
		}
		return os.NewSyscallError("setsockopt", optErr)
	}}
}
