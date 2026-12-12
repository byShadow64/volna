package dnsroute

import (
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPortOwnersLocalListeners(t *testing.T) {
	for _, network := range []string{"udp4", "tcp4", "udp6", "tcp6"} {
		t.Run(network, func(t *testing.T) {
			ip := net.IPv4(127, 0, 0, 1)
			if network[3] == '6' {
				ip = net.IPv6loopback
			}
			var port int
			if strings.HasPrefix(network, "udp") {
				conn, err := net.ListenUDP(network, &net.UDPAddr{IP: ip})
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				port = conn.LocalAddr().(*net.UDPAddr).Port
			} else {
				listener, err := net.ListenTCP(network, &net.TCPAddr{IP: ip})
				if err != nil {
					t.Fatal(err)
				}
				defer listener.Close()
				port = listener.Addr().(*net.TCPAddr).Port
			}
			want := strings.ToUpper(network) + " PID " + strconv.Itoa(os.Getpid())
			deadline := time.Now().Add(time.Second)
			for {
				got := portOwners(port)
				if slices.Contains(strings.Split(got, ", "), want) {
					return
				}
				if time.Now().After(deadline) {
					t.Fatalf("port %d: %q, want %q", port, got, want)
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
}

func TestPortOwnersFilter(t *testing.T) {
	for _, port := range []int{-1, 0, 65536} {
		if got := portOwners(port); got != "" {
			t.Errorf("invalid port %d: %s", port, got)
		}
	}
	for _, ip := range []string{"0.0.0.0", "127.0.0.1", "127.0.0.2", "127.0.0.3", "127.0.0.4", "::", "::1"} {
		if !dnsBindAddress(netip.MustParseAddr(ip)) {
			t.Errorf("ignored %s", ip)
		}
	}
	for _, ip := range []string{"127.0.0.0", "127.0.0.5", "127.0.1.1", "192.0.2.1", "2001:db8::1", "fe80::1"} {
		if dnsBindAddress(netip.MustParseAddr(ip)) {
			t.Errorf("unrelated address %s", ip)
		}
	}
}

func TestPortOwnersTableBounds(t *testing.T) {
	udp4 := ownerTables[0]
	// MIB_UDPTABLE_OWNER_PID with nonzero unused bytes in dwLocalPort.
	buf := []byte{5, 0, 0, 0,
		127, 0, 0, 4, 0, 53, 255, 255, 123, 0, 0, 0,
		0, 0, 0, 0, 0, 53, 0, 0, 123, 0, 0, 0,
		127, 0, 0, 1, 53, 0, 0, 0, 124, 0, 0, 0,
		127, 0, 0, 5, 0, 53, 0, 0, 125, 0, 0, 0,
		127, 0, 0, 1, 0, 53, 0, 0, 0, 0, 0, 0,
	}
	if got := udp4.appendOwners(nil, buf, 53); !slices.Equal(got, []string{"UDP4 PID 123"}) {
		t.Fatalf("wrong PID, duplicate or unrelated listener: %v", got)
	}
	for n := range len(buf) {
		if got := udp4.appendOwners(nil, buf[:n], 53); len(got) > 0 {
			t.Fatalf("accepted truncated table of length %d", n)
		}
	}
	binary.LittleEndian.PutUint32(buf, ^uint32(0))
	if got := udp4.appendOwners(nil, buf, 53); len(got) > 0 {
		t.Fatalf("accepted invalid entry count: %v", got)
	}
	buf = make([]byte, 4+12*(maxPortOwners+1))
	binary.LittleEndian.PutUint32(buf, maxPortOwners+1)
	for i := range maxPortOwners + 1 {
		row := buf[4+12*i:]
		binary.BigEndian.PutUint16(row[4:], 53)
		binary.LittleEndian.PutUint32(row[8:], uint32(i+1))
	}
	if got := udp4.appendOwners(nil, buf, 53); len(got) != maxPortOwners {
		t.Fatalf("unbounded output: %v", got)
	}
}
