// Package native provides Volna's browser mode. It is independent of winws2.
// Only TLS connections to explicitly selected profile or DNS domains are accepted.
package native

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/resolver"
)

type dialer interface {
	Dial(context.Context, string) (net.Conn, error)
}

type Hub struct {
	mu           sync.RWMutex
	closed       bool
	current      *Session
	addr         string
	server       *http.Server
	served       chan struct{}
	slots        chan struct{}
	newDialer    func(bool) dialer
	newDNSDialer func(dnsroute.Route) dialer
	familyDialer func(ipv6 bool) dialer // Set only on a dedicated AI listener.
	dns          catalog.Plan
	dnsDialers   map[dnsroute.Route]dialer
	active       map[*lease]context.CancelFunc
	tunnels      sync.WaitGroup
	routes       routingTable
}

type Session struct {
	hub     *Hub
	ctx     context.Context
	cancel  context.CancelFunc
	domains []string
	direct  []string
	exact   map[string]bool
	dialers map[string]dialer
}

func Listen() (*Hub, error) {
	return listenLoopback(0, nil)
}

// Use an exclusive loopback endpoint for both browser profiles. The regular
// profile gets an ephemeral port, while the separate AI window has a fixed PAC.
func listenLoopback(port uint16, familyDialer func(bool) dialer) (*Hub, error) {
	config := loopbackConfig()
	l, err := config.Listen(context.Background(), "tcp4", "127.0.0.1:"+strconv.Itoa(int(port)))
	if err != nil {
		return nil, err
	}
	return serve(l, familyDialer), nil
}

func serve(l net.Listener, familyDialer func(bool) dialer) *Hub {
	h := &Hub{
		addr: l.Addr().String(), slots: make(chan struct{}, 128),
		served:       make(chan struct{}),
		familyDialer: familyDialer,
		newDialer:    func(secure bool) dialer { return resolver.New(secure) },
		newDNSDialer: providerDialer,
		active:       make(map[*lease]context.CancelFunc),
	}
	h.server = &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192, ErrorLog: log.New(io.Discard, "", 0)}
	go func() {
		defer close(h.served)
		if err := h.server.Serve(l); err != nil {
			h.shutdown()
		}
	}()
	return h
}

func (h *Hub) shutdown() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	if h.current != nil {
		h.current.cancel()
		h.current = nil
	}
	h.dns, h.dnsDialers = nil, nil
	h.routes = routingTable{}
	for _, cancel := range h.active {
		cancel()
	}
}

func (h *Hub) Close() error {
	h.shutdown()
	err := h.server.Close()
	// Close can run before Serve registers the listener with http.Server.
	// In that case Serve itself releases the port when it sees shutdown.
	<-h.served
	// http.Server.Close does not wait for hijacked CONNECT sockets. No new
	// tunnel can be registered after shutdown has cleared both routing modes.
	h.tunnels.Wait()
	return err
}

func (h *Hub) Start(sel profiles.Selection) (*Session, error) {
	if h.familyDialer != nil {
		return nil, errAIMode
	}
	if err := sel.Validate(); err != nil {
		return nil, err
	}
	if !profiles.Native(sel.Profile) {
		return nil, errors.New("Выберите встроенный профиль")
	}
	return h.start(sel.DomainGroups())
}

func (h *Hub) start(groups []profiles.DomainGroup) (*Session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, errors.New("Локальная служба завершена")
	}
	if h.current != nil {
		return nil, errors.New("Встроенный профиль уже запущен")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		hub: h, ctx: ctx, cancel: cancel,
		direct: []string{}, exact: make(map[string]bool), dialers: make(map[string]dialer),
	}
	// Snapshot the validated routes. Keep one resolver (and its DNS cache)
	// per active mode, scoped to this session. Direct routes need neither.
	modes := make(map[string]dialer)
	for _, group := range groups {
		if site := profiles.CustomHost(group.Service); site != "" {
			s.exact[site] = true
		}
		if group.Route == "direct" {
			s.direct = append(s.direct, group.Domains...)
			continue
		}
		if _, ok := modes[group.Route]; !ok {
			if h.familyDialer != nil {
				modes[group.Route] = h.familyDialer(group.Route == "tcp6")
			} else {
				modes[group.Route] = h.newDialer(group.Route == "secure")
			}
		}
		s.domains = append(s.domains, group.Domains...)
		for _, domain := range group.Domains {
			s.dialers[domain] = modes[group.Route]
		}
	}
	h.current = s
	h.rebuildLocked()
	return s, nil
}

func (h *Hub) Address() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.current == nil && len(h.dns) == 0 {
		return ""
	}
	return h.addr
}

func (s *Session) Stop() error {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.cancel()
	if s.hub.current == s {
		s.hub.current = nil
		s.hub.rebuildLocked()
	}
	return nil
}
func (s *Session) Done() <-chan struct{} { return s.ctx.Done() }
func (s *Session) Err() error {
	return errors.New("Локальное подключение закрыто")
}

func (s *Session) dialerFor(host string) dialer {
	for _, domain := range s.domains {
		if domain == host || !s.exact[domain] && strings.HasSuffix(host, "."+domain) {
			return s.dialers[domain]
		}
	}
	return nil
}

func buildPAC(address string, routed, bypass []string, exact map[string]bool) []byte {
	if exact == nil {
		exact = map[string]bool{}
	}
	names, _ := json.Marshal(exact)
	domains, _ := json.Marshal(routed)
	direct, _ := json.Marshal(bypass)
	return fmt.Appendf(nil, `function FindProxyForURL(url,host) {
    var domains=%s, direct=%s;
    var exact=%s;
    host=host.toLowerCase();
    if (url.substring(0,6)!="https:" && url.substring(0,4)!="wss:") return "DIRECT";
    var port=url.split("/")[2].split(":")[1];
    if (port && port!="443") return "DIRECT";
    function matches(list) {
        for (var i=0;i<list.length;i++)
            if (host==list[i] || (!exact[list[i]] && dnsDomainIs(host,"."+list[i]))) return true;
        return false;
    }
    if (matches(direct)) return "DIRECT";
    return matches(domains) ? "PROXY %s" : "DIRECT";
}`, domains, direct, names, address)
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "GET" && r.Host == h.addr && r.URL.Path == "/volna.pac" {
		h.mu.RLock()
		pac := h.routes.pac
		h.mu.RUnlock()
		if len(pac) == 0 {
			http.Error(w, "inactive", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/x-ns-proxy-autoconfig")
		w.Write(pac)
		return
	}
	lease, status := h.reserve(r)
	if status != 0 {
		http.Error(w, http.StatusText(status), status)
		return
	}
	defer h.release(lease)
	// A browser may abandon CONNECT while DNS or TCP is still pending.
	// Limit request cancellation to this stage so a later half-close can
	// still drain the response from an established tunnel.
	ctx, cancel := context.WithTimeout(lease.ctx, 6*time.Second)
	stopDial := context.AfterFunc(r.Context(), cancel)
	upstream, err := lease.dial.Dial(ctx, lease.host)
	stopDial()
	cancel()
	if err != nil {
		if status := resolver.ProxyStatus(err); status != 0 {
			w.Header().Set("X-Volna-Proxy-Status", strconv.Itoa(status))
		}
		http.Error(w, "unavailable", http.StatusBadGateway)
		return
	}
	defer upstream.Close()
	if lease.ctx.Err() != nil || r.Context().Err() != nil {
		http.Error(w, "inactive", http.StatusServiceUnavailable)
		return
	}
	client, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "unavailable", http.StatusBadGateway)
		return
	}
	defer client.Close()
	stop := context.AfterFunc(lease.ctx, func() { client.Close(); upstream.Close() })
	defer stop()
	deadline := time.Now().Add(10 * time.Second)
	client.SetDeadline(deadline)
	upstream.SetDeadline(deadline)
	if _, err = io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	if err = forwardHello(buf.Reader, upstream, lease.host, lease.split); err != nil {
		return
	}
	client.SetDeadline(time.Time{})
	upstream.SetDeadline(time.Time{})
	// Bound memory to two small copy buffers per active tunnel. No traffic log.
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := relay(upstream, buf.Reader)
		tcp, ok := upstream.(*net.TCPConn)
		if err != nil || !ok || tcp.CloseWrite() != nil {
			upstream.Close()
			return
		}
		// Interrupt the normal read to enter idle-bounded response draining.
		tcp.SetReadDeadline(time.Now())
	}()
	relayResponse(client, upstream)
	client.Close()
	upstream.Close()
	<-done
}

// Inspect only the first unencrypted handshake. Go's TLS parser cannot write
// to the network and stops before key exchange. The browser and destination
// establish their own end-to-end secure connection.
type helloReader struct {
	net.Conn
	src     *bufio.Reader
	raw     []byte
	offset  int
	records int
}

// Feed crypto/tls one record at a time. Stop as soon as the parser reaches a
// complete ClientHello, even if later records are already buffered by HTTP.
func (r *helloReader) Read(dst []byte) (int, error) {
	const maxRecords = 32
	const maxBytes = (64 << 10) + 4 + 5*maxRecords
	if len(dst) == 0 {
		return 0, nil
	}
	if r.offset == len(r.raw) {
		if r.records >= maxRecords {
			return 0, errors.New("too many handshake records")
		}
		var header [5]byte
		if _, err := io.ReadFull(r.src, header[:]); err != nil {
			return 0, err
		}
		n := int(binary.BigEndian.Uint16(header[3:]))
		if header[0] != 22 || header[1] != 3 || n == 0 || n > 16384 || len(r.raw)+5+n > maxBytes {
			return 0, errors.New("invalid handshake")
		}
		r.raw = slices.Grow(r.raw, 5+n)
		r.raw = append(r.raw, header[:]...)
		r.raw = r.raw[:len(r.raw)+n]
		if _, err := io.ReadFull(r.src, r.raw[len(r.raw)-n:]); err != nil {
			return 0, err
		}
		r.records++
	}
	n := copy(dst, r.raw[r.offset:])
	r.offset += n
	return n, nil
}

func (*helloReader) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func forwardHello(r *bufio.Reader, w io.Writer, host string, split bool) error {
	hello := &helloReader{src: r}
	matched := false
	inspect := tls.Server(hello, &tls.Config{
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			matched = strings.EqualFold(hello.ServerName, host)
			return nil, io.EOF
		},
	})
	_ = inspect.Handshake()
	if !matched {
		return errors.New("unexpected server name")
	}
	if !split || hello.records > 1 {
		// Preserve DNS-only traffic and already fragmented ClientHellos.
		_, err := w.Write(hello.raw)
		return err
	}
	header, payload := hello.raw[:5], hello.raw[5:]
	// RFC 8446 section 5.1 permits handshake messages to span records.
	// Reframe the same ClientHello bytes. No local certificates or MITM.
	for _, part := range [][]byte{payload[:4], payload[4:]} {
		binary.BigEndian.PutUint16(header[3:], uint16(len(part)))
		if _, err := w.Write(slices.Concat(header[:], part)); err != nil {
			return err
		}
	}
	return nil
}
