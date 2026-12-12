package dnsroute

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

func TestLoopbackConflict(t *testing.T) {
	for _, network := range []string{"tcp4", "udp4"} {
		t.Run(network, func(t *testing.T) {
			// A real occupied socket on an OS-assigned port, including on
			// unprivileged Windows CI. No DNS policy or external network needed.
			var port int
			ip := net.IPv4(127, 0, 0, 1)
			if strings.HasPrefix(network, "tcp") {
				other, err := net.ListenTCP(network, &net.TCPAddr{IP: ip})
				if err != nil {
					t.Fatal(err)
				}
				defer other.Close()
				port = other.Addr().(*net.TCPAddr).Port
			} else {
				other, err := net.ListenUDP(network, &net.UDPAddr{IP: ip})
				if err != nil {
					t.Fatal(err)
				}
				defer other.Close()
				port = other.LocalAddr().(*net.UDPAddr).Port
			}
			s, err := listen(port, nil, func(string) Route { return Route{} })
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			want := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.2"), uint16(port))
			if s.Addr() != want || s.udp.LocalAddr().String() != want.String() {
				t.Fatal(s.Addr(), s.udp.LocalAddr())
			}
			if network == "udp4" {
				// The failed attempt must not retain TCP on the first address.
				free, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: ip, Port: port})
				if err != nil {
					t.Fatal(err)
				}
				free.Close()
			}
			for _, proto := range []string{"tcp4", "udp4"} {
				checkRefused(t, proto, want.String())
			}
		})
	}
}

func checkRefused(t *testing.T, network, endpoint string) {
	t.Helper()
	conn, err := net.DialTimeout(network, endpoint, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	query := wire(t, question("unselected.test", dns.TypeA))
	if strings.HasPrefix(network, "tcp") {
		query = append(binary.BigEndian.AppendUint16(nil, uint16(len(query))), query...)
	}
	if _, err := conn.Write(query); err != nil {
		t.Fatal(err)
	}
	packet := make([]byte, 512)
	if strings.HasPrefix(network, "tcp") {
		if _, err := io.ReadFull(conn, packet[:2]); err != nil {
			t.Fatal(err)
		}
		packet = make([]byte, binary.BigEndian.Uint16(packet))
		_, err = io.ReadFull(conn, packet)
	} else {
		var n int
		n, err = conn.Read(packet)
		packet = packet[:n]
	}
	var reply dns.Message
	if err != nil || reply.Unpack(packet) != nil || !reply.Response || reply.RCode != dns.RCodeRefused {
		t.Fatal(network, reply, err)
	}
}

func TestLoopbackExhausted(t *testing.T) {
	for _, block := range []string{"tcp", "udp"} {
		t.Run(block, func(t *testing.T) {
			testLoopbackExhausted(t, block)
		})
	}
}
func testLoopbackExhausted(t *testing.T, block string) {
	port := 0
	refuse := func(string) Route { return Route{} }
	for _, host := range []string{"127.0.0.1", "127.0.0.2", "127.0.0.3", "127.0.0.4"} {
		s, err := listen(port, nil, refuse)
		if err != nil {
			t.Fatal(host, err)
		}
		defer s.Close()
		if s.Addr().Addr().String() != host || port != 0 && int(s.Addr().Port()) != port {
			t.Fatal(s.Addr())
		}
		port = int(s.Addr().Port())
	}
	// All four IPv4 addresses are in use. Exercise the real v6 sockets,
	// including the DNS length prefix over TCP, before filling that slot.
	addr := net.JoinHostPort("::1", strconv.Itoa(port))
	probe, err := net.Listen("tcp6", addr)
	if err == nil {
		probe.Close()
		server, err := listen(port, nil, refuse)
		if err != nil {
			t.Fatal(err)
		}
		defer server.Close()
		if server.Addr().String() != addr || server.udp.LocalAddr().String() != addr {
			t.Fatal(server.Addr())
		}
		checkRefused(t, "tcp6", addr)
		checkRefused(t, "udp6", addr)
		server.Close()
		if block == "udp" {
			other, err := net.ListenPacket("udp6", addr)
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
		} else {
			other, err := net.Listen("tcp6", addr)
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
		}
	}
	s, err := listen(port, nil, refuse)
	if s != nil {
		s.Close()
		t.Fatal("unexpected listener beyond the fixed loopback pool")
	}
	if !errors.Is(err, errListen) || !strings.Contains(err.Error(), "Браузер") || strings.Contains(err.Error(), "bind") {
		t.Fatal(err)
	}
}
