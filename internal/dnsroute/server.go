package dnsroute

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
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
	mu          sync.Mutex
	pending     map[queryKey]*pendingQuery
}

// Listen binds both transports on one loopback address or leaves neither running.
// selectRoute is called concurrently with a lowercase hostname
// without its trailing dot. Returning an empty route refuses the request without DNS I/O.
func Listen(selectRoute func(host string) Route) (*Server, error) {
	return listen(53, client, selectRoute)
}

func listen(port int, c *http.Client, choose func(string) Route) (*Server, error) {
	return listenWithRetry(port, c, choose, time.Sleep)
}

func listenWithRetry(port int, c *http.Client, choose func(string) Route, wait func(time.Duration)) (*Server, error) {
	if choose == nil {
		return nil, errProvider
	}
	if s, _ := listenOnce(port, c, choose); s != nil {
		return s, nil
	}
	// A recently closed listener may still hold the port. Retry the whole
	// pool once and report only the failures that are still present.
	wait(225 * time.Millisecond)
	s, failures := listenOnce(port, c, choose)
	if s != nil {
		return s, nil
	}
	if port == 0 {
		return nil, listenError("Не удалось открыть TCP и UDP на общем динамическом порту.")
	}
	return nil, failures.diagnostic(portOwners(port))
}

func listenOnce(port int, c *http.Client, choose func(string) Route) (*Server, listenFailures) {
	config := dnsListenConfig()
	var failures listenFailures
	// A single wildcard IPv4 listener can reserve every 127.x endpoint.
	// NRPT also accepts ::1. Bind IPv6-only sockets, never a dual-stack
	// wildcard or a shared port, even when only one protocol is blocked.
	for _, host := range [...]string{"127.0.0.1", "127.0.0.2", "127.0.0.3", "127.0.0.4", "::1"} {
		family := "4"
		if host == "::1" {
			family = "6"
		}
		tcp, udp := listenPair(&config, family, net.JoinHostPort(host, strconv.Itoa(port)), &failures)
		if tcp == nil {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		s := &Server{ctx: ctx, cancel: cancel, tcp: tcp.(*net.TCPListener), udp: udp.(*net.UDPConn), client: c, selectRoute: choose, workers: make(chan struct{}, 48)}
		s.wg.Add(2)
		go s.serveUDP()
		go s.serveTCP()
		return s, listenFailures{}
	}
	return nil, failures
}

// NRPT requires the same address and port for both protocols. Keep the
// first socket open while acquiring the second. Only the diagnostic control
// uses port zero. Windows can exclude a whole range of TCP-assigned ports
// from UDP, so let UDP choose once too if the first pair fails there.
func listenPair(config *net.ListenConfig, family, address string, failures *listenFailures) (net.Listener, net.PacketConn) {
	ctx := context.Background()
	tcp, err := config.Listen(ctx, "tcp"+family, address)
	if err != nil {
		failures.record("TCP"+family, err)
		return nil, nil
	}
	udp, err := config.ListenPacket(ctx, "udp"+family, tcp.Addr().String())
	if err == nil {
		return tcp, udp
	}
	tcp.Close()
	failures.record("UDP"+family, err)
	if !strings.HasSuffix(address, ":0") {
		return nil, nil
	}
	udp, err = config.ListenPacket(ctx, "udp"+family, address)
	if err != nil {
		failures.record("UDP"+family, err)
		return nil, nil
	}
	tcp, err = config.Listen(ctx, "tcp"+family, udp.LocalAddr().String())
	if err != nil {
		udp.Close()
		failures.record("TCP"+family, err)
		return nil, nil
	}
	return tcp, udp
}

type listenFailures struct {
	steps     map[string][]string
	otherCode bool
}

func (f *listenFailures) record(network string, err error) {
	// Never include the raw system error, which may contain local paths
	// or endpoint addresses. UDP initialization may fail after bind.
	var op *os.SyscallError
	var stage string
	if errors.As(err, &op) {
		switch op.Syscall {
		case "socket", "setsockopt", "bind", "listen", "wsaioctl":
			stage = op.Syscall
		}
	}
	var code syscall.Errno
	if errors.As(err, &code) {
		stage = strings.TrimSpace(stage + " " + strconv.FormatUint(uint64(code), 10))
	}
	if stage == "" {
		stage = "unknown"
	}
	if code != 10013 { // WSAEACCES
		f.otherCode = true
	}
	if f.steps == nil {
		f.steps = make(map[string][]string)
	}
	if !slices.Contains(f.steps[network], stage) {
		f.steps[network] = append(f.steps[network], stage)
	}
}

type listenError string

func (e listenError) Error() string { return string(e) }
func (listenError) Unwrap() error   { return errListen }

func (f listenFailures) diagnostic(owners string) error {
	label := errListen.Error()
	if owners == "" && len(f.steps) > 0 && !f.otherCode {
		label = "Windows запретила открыть порт 53 для DNS. Выберите «Браузер»."
	}
	// Group repeated loopback failures and the matching owner records.
	// Keep the stage and code even if the socket table also contains a PID.
	var parts []string
	for _, network := range []string{"TCP4", "UDP4", "TCP6", "UDP6"} {
		steps := f.steps[network]
		for owner := range strings.SplitSeq(owners, ", ") {
			if pid, ok := strings.CutPrefix(owner, network+" "); ok && !slices.Contains(steps, pid) {
				steps = append(steps, pid)
			}
		}
		if len(steps) != 0 {
			parts = append(parts, network+" "+strings.Join(steps, " "))
		}
	}
	if len(parts) == 0 {
		return errListen
	}
	detail := strings.Join(parts, ", ")
	const limit = 192 // ASCII only
	if len(detail) > limit {
		prefix := detail[:limit-3]
		cut := max(strings.LastIndex(prefix, ", "), strings.LastIndex(prefix, " PID "))
		if cut < 0 {
			cut = limit - 3
		}
		detail = detail[:cut] + "..."
	}
	return listenError(label + " (" + detail + ")")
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

// A transient receive/accept error must not strand Windows DNS rules
// pointing at a dead loopback server. Back off on persistent failures and
// interrupt the wait immediately when the owner stops the listener.
func retryListener(ctx context.Context, err error, delay *time.Duration) bool {
	if errors.Is(err, net.ErrClosed) {
		return false
	}
	next := 2 * (*delay)
	*delay = min(time.Second, max(10*time.Millisecond, next))
	select {
	case <-ctx.Done():
		return false
	case <-time.After(*delay):
		return true
	}
}

func (s *Server) serveUDP() {
	defer s.wg.Done()
	// A short receive buffer would raise WSAEMSGSIZE on Windows.
	buf := make([]byte, 65535)
	var delay time.Duration
	for {
		n, addr, err := s.udp.ReadFromUDPAddrPort(buf)
		if err != nil {
			if retryListener(s.ctx, err, &delay) {
				continue
			}
			return
		}
		delay = 0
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
	var delay time.Duration
	for {
		conn, err := s.tcp.AcceptTCP()
		if err != nil {
			if retryListener(s.ctx, err, &delay) {
				continue
			}
			return
		}
		delay = 0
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

type queryKey struct {
	route Route
	host  string
	kind  dns.Type
}

type pendingQuery struct {
	done   chan struct{}
	shared bool
	reply  dns.Message
	err    error
}

// A retransmit can arrive while a slow primary gives way to its backup.
// Share only concurrent requests under this listener's lifetime and policy.
// Remove the entry before waking waiters. Never cache an error or answer.
func (s *Server) resolve(key queryKey, q dns.Message) (dns.Message, error) {
	s.mu.Lock()
	call := s.pending[key]
	if call == nil {
		call = &pendingQuery{done: make(chan struct{})}
		if s.pending == nil {
			s.pending = make(map[queryKey]*pendingQuery)
		}
		s.pending[key] = call
		s.mu.Unlock()
		call.reply, call.err = key.route.exchange(s.ctx, s.client, q)
		s.mu.Lock()
		delete(s.pending, key)
		close(call.done)
		s.mu.Unlock()
	} else {
		call.shared = true
		s.mu.Unlock()
		select {
		case <-call.done:
		case <-s.ctx.Done():
			return dns.Message{}, s.ctx.Err()
		}
	}
	reply := call.reply
	if call.shared {
		// Pack mutates resource headers. Each client also owns its question
		// spelling, ID, recursion flag and (in answer) UDP payload limit.
		reply.Answers = slices.Clone(reply.Answers)
		reply.Questions, reply.ID, reply.RecursionDesired = q.Questions, q.ID, q.RecursionDesired
	}
	return reply, call.err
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
		host := bare(question.Name)
		route := s.selectRoute(host)
		switch {
		case !route.valid():
			reply.RCode = dns.RCodeRefused
		case !addressType(question.Type):
			reply.RCode = dns.RCodeNotImplemented
		default:
			if upstream, err := s.resolve(queryKey{route, host, question.Type}, q); err == nil {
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
