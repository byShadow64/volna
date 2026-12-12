package resolver

import (
	"net/netip"
	"slices"

	"github.com/byShadow64/volna/internal/netguard"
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

// Alternate families to keep a prompt path to both IPv4 and IPv6. Within
// each family, preserve the DNS order except for a previously successful IP.
func dialOrder(ips []netip.Addr, winner netip.Addr) []netip.Addr {
	if len(ips) < 2 {
		return ips
	}
	var a, b [maxAddresses]netip.Addr
	first, second := a[:0], b[:0]
	if winner.IsValid() {
		first = append(first, winner)
	}
	for _, ip := range ips {
		switch {
		case ip == winner:
			continue
		case ip.Is6() == winner.Is6():
			first = append(first, ip)
		default:
			second = append(second, ip)
		}
	}
	out := make([]netip.Addr, 0, len(ips))
	for len(first)+len(second) > 0 {
		if len(first) > 0 {
			out = append(out, first[0])
			first = first[1:]
		}
		first, second = second, first
	}
	return out
}
