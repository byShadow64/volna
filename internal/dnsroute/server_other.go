//go:build !windows

package dnsroute

import "net"

func dnsListenConfig() net.ListenConfig { return net.ListenConfig{} }
