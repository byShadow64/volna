package dnsroute

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"syscall"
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
			s, err := listenWithRetry(port, nil, func(string) Route { return Route{} }, func(time.Duration) {
				t.Fatal("delayed a successful loopback fallback")
			})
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
	var first *Server
	refuse := func(string) Route { return Route{} }
	for _, host := range []string{"127.0.0.1", "127.0.0.2", "127.0.0.3", "127.0.0.4"} {
		s, err := listen(port, nil, refuse)
		if err != nil {
			t.Fatal(host, err)
		}
		defer s.Close()
		if first == nil {
			first = s
		}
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
	pauses := 0
	wait := func(d time.Duration) {
		pauses++
		if d < 200*time.Millisecond || d > 250*time.Millisecond {
			t.Fatalf("unexpected retry delay %v", d)
		}
	}
	s, err := listenWithRetry(port, nil, refuse, wait)
	if s != nil {
		s.Close()
		t.Fatal("unexpected listener beyond the fixed loopback pool")
	}
	if pauses != 1 || !errors.Is(err, errListen) || !strings.Contains(err.Error(), "Браузер") ||
		strings.Count(err.Error(), "TCP4 ") != 1 || strings.Contains(err.Error(), "127.0.") ||
		(!strings.Contains(err.Error(), "TCP4 bind ") && !strings.Contains(err.Error(), "TCP4 listen ")) {
		t.Fatalf("pauses=%d, error=%v", pauses, err)
	}
	// Simulate a transient conflict ending during the only retry delay.
	pauses = 0
	s, err = listenWithRetry(port, nil, refuse, func(d time.Duration) {
		wait(d)
		if err := first.Close(); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if pauses != 1 || s.Addr().Addr().String() != "127.0.0.1" || int(s.Addr().Port()) != port {
		t.Fatalf("pauses=%d, endpoint=%s", pauses, s.Addr())
	}
}

func TestListenFailureDiagnostics(t *testing.T) {
	failure := func(stage string, code syscall.Errno) error {
		return &net.OpError{Op: "listen", Net: "private", Err: os.NewSyscallError(stage, code)}
	}
	var f listenFailures
	f.record("TCP4", failure("bind", 10013))
	f.record("UDP4", failure("setsockopt", 10013))
	f.record("TCP4", failure("bind", 10013))
	f.record("UDP6", failure("wsaioctl", 10013))
	err := f.diagnostic("")
	if !errors.Is(err, errListen) || !strings.HasPrefix(err.Error(), "Windows запретила") ||
		!strings.HasSuffix(err.Error(), "(TCP4 bind 10013, UDP4 setsockopt 10013, UDP6 wsaioctl 10013)") {
		t.Fatalf("missing access denial or failure stage: %v", err)
	}
	err = f.diagnostic("TCP4 PID 123, TCP4 PID 123, UDP6 PID 456")
	if !errors.Is(err, errListen) || err.Error() != errListen.Error()+" (TCP4 bind 10013 PID 123, UDP4 setsockopt 10013, UDP6 wsaioctl 10013 PID 456)" {
		t.Fatalf("incorrect owner information: %v", err)
	}
	f.record("TCP4", failure("listen", 10048))
	f.record("TCP6", failure("private/path", 10047))
	err = f.diagnostic("")
	if !strings.HasPrefix(err.Error(), errListen.Error()) || !strings.Contains(err.Error(), "listen 10048") ||
		!strings.Contains(err.Error(), "TCP6 10047") || strings.Contains(err.Error(), "private") {
		t.Fatalf("mixed error report: %v", err)
	}
}

func TestListenFailureDetailLimit(t *testing.T) {
	var f listenFailures
	for i := range 5 {
		f.record("TCP4", os.NewSyscallError("setsockopt", syscall.Errno(1000000000+i)))
	}
	var owners []string
	for i := range 6 {
		owners = append(owners, "UDP6 PID "+strconv.Itoa(1000000000+i))
	}
	msg := f.diagnostic(strings.Join(owners, ", ")).Error()
	if len(msg) > len(errListen.Error())+3+192 || !strings.HasSuffix(msg, "...)") || !strings.Contains(msg, "UDP6 PID 1000000000") {
		t.Fatalf("unbounded diagnostic: %s", msg)
	}
}

func TestTruncatedAndInvalidTCPFrames(t *testing.T) {
	response := wire(t, dns.Message{Header: dns.Header{Response: true}})
	for name, frame := range map[string][]byte{
		"short length": {0, 11}, "oversized": {0x10, 1}, "partial body": {0, 12, 1, 2},
		"response instead of request": append([]byte{0, 12}, response...),
		"client gone during write":    append([]byte{0, 12}, make([]byte, 12)...),
	} {
		t.Run(name, func(t *testing.T) {
			c, peer := net.Pipe()
			defer peer.Close()
			s := &Server{ctx: t.Context()}
			done := make(chan struct{})
			go func() { defer close(done); s.stream(c) }()
			peer.SetDeadline(time.Now().Add(time.Second))
			if _, err := peer.Write(frame); err != nil {
				t.Fatal(err)
			}
			if name == "partial body" || name == "client gone during write" {
				peer.Close()
			} else if _, err := peer.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
				t.Fatal(err)
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("stream did not exit")
			}
		})
	}
}

func TestShutdownClosesIdleStream(t *testing.T) {
	c, peer := net.Pipe()
	defer peer.Close()
	ctx, cancel := context.WithCancel(t.Context())
	s := &Server{ctx: ctx}
	done := make(chan struct{})
	go func() { defer close(done); s.stream(c) }()
	peer.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := peer.Write([]byte{0}); err != nil {
		cancel()
		t.Fatal(err)
	}
	cancel()
	if _, err := peer.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	<-done
}

func TestBusyListenerRecovers(t *testing.T) {
	s, err := listen(0, nil, func(string) Route { return Route{} })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	addr := s.Addr().String()
	for range cap(s.workers) {
		s.workers <- struct{}{}
	}
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatal("busy listener did not close the new connection", err)
	}
	for range cap(s.workers) {
		<-s.workers
	}
	u, err := net.DialTimeout("udp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	u.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := u.Write(make([]byte, maxQuery+1)); err != nil {
		t.Fatal(err)
	}
	q := question("example.org", dns.TypeA)
	if _, err := u.Write(wire(t, q)); err != nil {
		t.Fatal(err)
	}
	var message dns.Message
	buf := make([]byte, 512)
	if n, err := u.Read(buf); err != nil || message.Unpack(buf[:n]) != nil || message.ID != q.ID || message.RCode != dns.RCodeRefused {
		t.Fatal(message, err)
	}
	checkRefused(t, "tcp4", addr)
}

// Simulate WSAEACCES on the port assigned by the TCP allocator. Only the
// diagnostic can request a fresh UDP port. The policy listener stays fixed.
func TestControlPortUsesBothAllocators(t *testing.T) {
	const endpoint = "127.0.0.1:0"
	for _, failure := range []string{"success", "udp4", "tcp4"} {
		t.Run(failure, func(t *testing.T) {
			config := dnsListenConfig()
			control := config.Control
			var triedUDP, denied bool
			var secondAddr string
			config.Control = func(network, addr string, raw syscall.RawConn) error {
				// Linux may retry the same endpoint with plain TCP after
				// MPTCP fails. Inject errors by endpoint, not syscall count.
				switch {
				case network == "udp4" && addr != endpoint:
					denied = true
					return os.NewSyscallError("bind", syscall.Errno(10013))
				case network == "udp4":
					triedUDP = true
				case network == "tcp4" && addr != endpoint:
					secondAddr = addr
				}
				if triedUDP && network == failure {
					return os.NewSyscallError("bind", syscall.Errno(10013))
				}
				if control != nil {
					return control(network, addr, raw)
				}
				return nil
			}
			var failures listenFailures
			tcp, udp := listenPair(&config, "4", endpoint, &failures)
			if tcp != nil {
				defer tcp.Close()
			}
			if udp != nil {
				defer udp.Close()
			}
			if !denied || !triedUDP || (secondAddr == "") != (failure == "udp4") {
				t.Fatalf("denied=%v UDP=%v second=%q", denied, triedUDP, secondAddr)
			}
			if failure == "success" {
				if tcp == nil || udp == nil || tcp.Addr().String() != secondAddr || udp.LocalAddr().String() != secondAddr {
					t.Fatal(secondAddr, failures)
				}
			} else if tcp != nil || udp != nil {
				t.Fatal(tcp, udp)
			} else if failure == "tcp4" {
				reuse, err := net.ListenPacket("udp4", secondAddr)
				if err != nil {
					t.Fatal("leaked UDP socket", err)
				}
				reuse.Close()
			}
		})
	}
}
