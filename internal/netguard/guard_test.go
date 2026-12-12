package netguard

import (
	"net/netip"
	"strings"
	"testing"
)

func TestPublicAddressPolicy(t *testing.T) {
	for _, raw := range []string{
		"8.8.8.8", "1.1.1.1", "::ffff:1.1.1.1", "2606:4700:4700::1111",
		"100.63.255.255", "100.128.0.0",
	} {
		if !Public(netip.MustParseAddr(raw)) {
			t.Errorf("public address rejected: %s", raw)
		}
	}
	for _, raw := range []string{
		"", "0.0.0.0", "127.0.0.1", "127.255.255.255", "10.0.0.1", "172.16.0.1",
		"192.168.0.1", "100.64.0.0", "100.127.255.255", "169.254.1.1", "192.0.2.1",
		"198.18.0.1", "198.51.100.1", "203.0.113.1", "224.0.0.1", "255.255.255.255",
		"::", "::1", "::ffff:127.0.0.1", "::ffff:192.168.1.1", "::ffff:203.0.113.9",
		"64:ff9b::1", "2001::1", "2001:db8::1", "2002::1", "3fff::1234", "fc00::1",
		"fe80::1%1", "ff02::1", "2606:4700:4700::1111%eth0",
	} {
		addr, _ := netip.ParseAddr(raw)
		if Public(addr) {
			t.Errorf("special, scoped or invalid address accepted: %s", raw)
		}
	}
}

func TestDNSLabelLimits(t *testing.T) {
	label := strings.Repeat("a", 63)
	longest := strings.Repeat(label+".", 3) + strings.Repeat("z", 61)
	for _, name := range []string{"a.b", "WWW.Example.org", "xn--e1afmkfd.xn--p1ai", longest} {
		if !ValidName(name) {
			t.Errorf("valid name rejected: %q", name)
		}
	}
	for _, name := range []string{
		"", "localhost", ".example.org", "a..b", "a.b.", "a.-b", "a-.b", "a.b-",
		"host.123", "127.0.0.1", "a.b:443", "a.b\n", "a\x00.b", "имя.test",
		"K.test", "a.ｅxample", label + "b.test", longest + "a",
	} {
		if ValidName(name) {
			t.Errorf("invalid name accepted: %q", name)
		}
	}
}
