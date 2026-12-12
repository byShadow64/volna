package dnsroute

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

type Server struct {
	ctx            context.Context
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	once           sync.Once
	udp            *net.UDPConn
	tcp            *net.TCPListener
	client         *http.Client
	selectProvider func(string) string
	workers        chan struct{}
}

// Listen binds both transports on IPv4 loopback or leaves neither running.
// selectProvider is called concurrently with a lowercase hostname
// without its trailing dot. Returning an empty provider refuses the request without DNS I/O.
func Listen(selectProvider func(host string) string) (*Server, error) {
	return listen(53, client, selectProvider)
}

func listen(port int, c *http.Client, choose func(string) string) (*Server, error) {
	if choose == nil {
		return nil, errProvider
	}
	tcp, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return nil, err
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: tcp.Addr().(*net.TCPAddr).Port})
	if err != nil {
		tcp.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{ctx: ctx, cancel: cancel, tcp: tcp, udp: udp, client: c, selectProvider: choose, workers: make(chan struct{}, 48)}
	s.wg.Add(2)
	go s.serveUDP()
	go s.serveTCP()
	return s, nil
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
		provider := s.selectProvider(bare(question.Name))
		switch {
		case providers[provider] == "":
			reply.RCode = dns.RCodeRefused
		case !addressType(question.Type):
			reply.RCode = dns.RCodeNotImplemented
		default:
			if upstream, err := exchange(s.ctx, s.client, provider, q); err == nil {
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
