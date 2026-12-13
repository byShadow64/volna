//go:build !windows

package native

import "net"

func loopbackConfig() net.ListenConfig { return net.ListenConfig{} }
