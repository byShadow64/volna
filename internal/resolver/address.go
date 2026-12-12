package resolver

import (
	"github.com/byShadow64/volna/internal/netguard"
	"net/netip"
	"slices"
)

func publicOnly(ips []netip.Addr) []netip.Addr {
	var out []netip.Addr
	n4, n6 := 0, 0
	for _, ip := range ips {
		if !netguard.Public(ip) {
			continue
		}
		ip = ip.Unmap()
		if slices.Contains(out, ip) {
			continue
		}
		if ip.Is4() {
			if n4 >= maxAddresses {
				continue
			}
			n4++
		} else {
			if n6 >= maxAddresses {
				continue
			}
			n6++
		}
		out = append(out, ip)
	}
	return out
}
