//go:build !windows

package dnsroute

func portOwners(port int) string { return "" }
