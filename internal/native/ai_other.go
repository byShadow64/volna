//go:build !windows

package native

import "net"

func aiListenConfig() net.ListenConfig { return net.ListenConfig{} }
