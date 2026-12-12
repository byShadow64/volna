package dnsroute

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

var errListen = errors.New("DNS Windows не запущен. Порт 53 недоступен. Выберите «Браузер».")

type Server struct {
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	once        sync.Once
	udp         *net.UDPConn
	tcp         *net.TCPListener
	client      *http.Client
	selectRoute func(string) Route
	workers     chan struct{}
}

// Listen binds both transports on one loopback address or leaves neither running.
// selectRoute is called concurrently with a lowercase hostname
// without its trailing dot. Returning an empty route refuses the request without DNS I/O.
func Listen(selectRoute func(host string) Route) (*Server, error) {
	return listen(53, client, selectRoute)
}

func listen(port int, c *http.Client, choose func(string) Route) (*Server, error) {
	if choose == nil {
		return nil, errProvider
	}
	config := dnsListenConfig()
	var failures []string
	record := func(network string, err error) {
		var code syscall.Errno
		if errors.As(err, &code) {
			network += " " + strconv.FormatUint(uint64(code), 10)
		}
		if len(failures) == 0 || failures[len(failures)-1] != network {
			failures = append(failures, network)
		}
	}
	// A single wildcard IPv4 listener can reserve every 127.x endpoint.
	// NRPT also accepts ::1. Bind IPv6-only sockets, never a dual-stack
	// wildcard or a shared port, even when only one protocol is blocked.
	for _, host := range [...]string{"127.0.0.1", "127.0.0.2", "127.0.0.3", "127.0.0.4", "::1"} {
		family := "4"
		if host == "::1" {
			family = "6"
		}
		tcp, err := config.Listen(context.Background(), "tcp"+family, net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			record("TCP"+family, err)
			continue
		}
		// NRPT sends both protocols to one address. Hold TCP while acquiring
		// UDP and release it before trying the next loopback address.
		udp, err := config.ListenPacket(context.Background(), "udp"+family, tcp.Addr().String())
		if err != nil {
			tcp.Close()
			record("UDP"+family, err)
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		s := &Server{ctx: ctx, cancel: cancel, tcp: tcp.(*net.TCPListener), udp: udp.(*net.UDPConn), client: c, selectRoute: choose, workers: make(chan struct{}, 48)}
		s.wg.Add(2)
		go s.serveUDP()
		go s.serveTCP()
		return s, nil
	}
	// Inspect the socket table only on failure. Never infer ownership
	// from WSAEACCES alone. A policy or port exclusion can also cause it.
	detail := portOwners(port)
	if detail == "" {
		detail = strings.Join(failures, ", ")
	}
	return nil, fmt.Errorf("%w (%s)", errListen, detail)
}

// Addr is the loopback endpoint held by both TCP and UDP.
func (s *Server) Addr() netip.AddrPort {
	addr := s.tcp.Addr().(*net.TCPAddr).AddrPort()
	return netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port())
}

func (s *Server) Close() error {
	var err error
	s.once.Do(func() {
		s.cancel()
		err = errors.Join(s.tcp.Close(), s.udp.Close())
		s.wg.Wait()
	})
	return err
}

func (s *Server) worker(fn func()) bool {
	select {
	case s.workers <- struct{}{}:
		s.wg.Add(1)
		go func() { defer s.wg.Done(); defer func() { <-s.workers }(); fn() }()
		return true
	default:
		return false
	}
}

func (s *Server) serveUDP() {
	defer s.wg.Done()
	// A short receive buffer would raise WSAEMSGSIZE on Windows.
	buf := make([]byte, 65535)
	for {
		n, addr, err := s.udp.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		if !addr.Addr().IsLoopback() || n > maxQuery {
			continue
		}
		packet := append([]byte(nil), buf[:n]...)
		s.worker(func() {
			if out := s.answer(packet, true); len(out) > 0 {
				s.udp.WriteToUDPAddrPort(out, addr)
			}
		})
	}
}

func (s *Server) serveTCP() {
	defer s.wg.Done()
	for {
		conn, err := s.tcp.AcceptTCP()
		if err != nil {
			return
		}
		if !conn.RemoteAddr().(*net.TCPAddr).IP.IsLoopback() || !s.worker(func() { s.stream(conn) }) {
			conn.Close()
		}
	}
}

func (s *Server) stream(conn net.Conn) {
	defer conn.Close()
	stop := context.AfterFunc(s.ctx, func() { conn.Close() })
	defer stop()
	var prefix [2]byte
	for range 16 {
		conn.SetDeadline(time.Now().Add(6 * time.Second))
		if _, err := io.ReadFull(conn, prefix[:]); err != nil {
			return
		}
		n := binary.BigEndian.Uint16(prefix[:])
		if n < 12 || n > maxQuery {
			return
		}
		packet := make([]byte, n)
		if _, err := io.ReadFull(conn, packet); err != nil {
			return
		}
		out := s.answer(packet, false)
		if len(out) == 0 || len(out) > 65535 {
			return
		}
		binary.BigEndian.PutUint16(prefix[:], uint16(len(out)))
		if _, err := conn.Write(append(prefix[:], out...)); err != nil {
			return
		}
	}
}

func (s *Server) answer(packet []byte, udp bool) []byte {
	// Never answer a response, including malformed ones.
	if len(packet) < 12 || packet[2]&0x80 != 0 {
		return nil
	}
	q, err := parse(packet)
	reply := dns.Message{Header: dns.Header{ID: binary.BigEndian.Uint16(packet), Response: true, RecursionDesired: q.RecursionDesired, RecursionAvailable: true, RCode: dns.RCodeFormatError}}
	if err == nil {
		reply.Questions = q.Questions
		question := q.Questions[0]
		route := s.selectRoute(bare(question.Name))
		switch {
		case !route.valid():
			reply.RCode = dns.RCodeRefused
		case !addressType(question.Type):
			reply.RCode = dns.RCodeNotImplemented
		default:
			if upstream, err := route.exchange(s.ctx, s.client, q); err == nil {
				reply = upstream
			} else {
				reply.RCode = dns.RCodeServerFailure
			}
		}
	}
	out, _ := reply.Pack()
	limit := 512
	if err == nil && len(q.Additionals) > 0 {
		limit = min(1232, max(512, int(q.Additionals[0].Header.Class)))
	}
	if udp && len(out) > limit {
		reply.Answers = nil
		reply.Truncated = true
		out, _ = reply.Pack()
	}
	return out
}
