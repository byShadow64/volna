// Package resolver connects an already allowlisted DNS name to a public HTTPS
// endpoint. The caller must enforce the service list before calling Dial.
package resolver

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/byShadow64/volna/internal/netguard"
)

const (
	maxCache     = 128
	maxLookups   = 32
	maxAddresses = 3 // per IP family
)

var (
	errDNS  = errors.New("не удалось получить публичный адрес сервиса")
	errDial = errors.New("не удалось подключиться к сервису по HTTPS")
)

type entry struct {
	ips     []netip.Addr
	expires time.Time
}

type pending struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	ips     []netip.Addr
	err     error
}

// Resolver has an independent bounded cache per browser session and DNS mode.
type Resolver struct {
	lookup func(context.Context, string) ([]netip.Addr, time.Duration, error)
	dial   func(context.Context, string, string) (net.Conn, error)
	slots  chan struct{}
	secure bool
	proxy  func(*http.Request) (*url.URL, error)

	mu      sync.Mutex
	cache   map[string]entry
	flights map[string]*pending
}

// New selects either strict Google DNS-over-HTTPS (true) or system DNS (false).
// A failed encrypted lookup never falls back to system DNS.
func New(secure bool) *Resolver {
	r := &Resolver{
		secure: secure, proxy: http.ProxyFromEnvironment,
		slots:   make(chan struct{}, 64),
		cache:   make(map[string]entry),
		flights: make(map[string]*pending),
		dial:    (&net.Dialer{Timeout: 1500 * time.Millisecond}).DialContext,
		lookup: func(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
			// Use an absolute name to avoid DNS search-suffix expansion.
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host+".")
			return ips, 15 * time.Second, err
		},
	}
	if secure {
		d := dnsClient{client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}}
		r.lookup = d.lookup
	}
	return r
}

// Dial always targets TCP port 443. Direct dials receive validated address
// literals. An explicit HTTPS proxy instead owns DNS resolution for its tunnel.
func (r *Resolver) Dial(ctx context.Context, hostname string) (net.Conn, error) {
	if !netguard.ValidName(hostname) {
		return nil, errDNS
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	host := strings.ToLower(hostname)
	req := connectRequest(host)
	proxy, err := r.proxy(req)
	if err != nil {
		return nil, errProxy
	}
	if proxy != nil {
		return r.tunnel(ctx, proxy, req)
	}
	ips, err := r.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	// Also stagger candidates within a family: a single unresponsive IPv4
	// endpoint should not block an IPv4-only site for the full dial timeout.
	// Allow two attempts per connection and share the global dial budget.
	results := make(chan attempt)
	remaining := ips
	active := 0
	for ctx.Err() == nil {
		if len(remaining) > 0 {
			go r.connect(ctx, remaining[0], results)
			remaining = remaining[1:]
			active++
		}
		if active == 0 {
			return nil, errDial
		}
		var fallback <-chan time.Time
		if active < 2 && len(remaining) > 0 {
			fallback = time.After(175 * time.Millisecond)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-fallback:
		case result := <-results:
			active--
			if result.conn == nil {
				continue // A rejected connection frees a slot immediately.
			}
			if err := ctx.Err(); err != nil {
				result.conn.Close()
				return nil, err
			}
			if result.ip != ips[0] {
				r.prefer(host, ips, result.ip)
			}
			return result.conn, nil
		}
	}
	return nil, ctx.Err()
}

type attempt struct {
	ip   netip.Addr
	conn net.Conn
}

func (r *Resolver) connect(ctx context.Context, ip netip.Addr, results chan<- attempt) {
	select {
	case r.slots <- struct{}{}:
	case <-ctx.Done():
		return
	}
	conn, err := r.dial(ctx, "tcp", net.JoinHostPort(ip.String(), "443"))
	<-r.slots
	if err != nil {
		conn = nil
	}
	select {
	case results <- attempt{ip, conn}:
	case <-ctx.Done():
		// Another address won, or the browser disconnected.
		if conn != nil {
			conn.Close()
		}
	}
}

// Prefer the successful endpoint only for this exact DNS answer. The cached
// lists are immutable: concurrent dials keep their own ordering, and a late
// winner cannot replace a fresh lookup or extend the original TTL.
func (r *Resolver) prefer(host string, ips []netip.Addr, winner netip.Addr) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cached, ok := r.cache[host]
	if !ok || &cached.ips[0] != &ips[0] || !time.Now().Before(cached.expires) {
		return
	}
	cached.ips = dialOrder(ips, winner)
	r.cache[host] = cached
}

// Each browser tab may open several connections at once. Share the DNS query,
// but cancel it promptly if all waiters have left.
func (r *Resolver) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	if cached, ok := r.cache[host]; ok && time.Now().Before(cached.expires) {
		r.mu.Unlock()
		return cached.ips, nil
	}
	p := r.flights[host]
	if p == nil {
		if len(r.flights) >= maxLookups {
			r.mu.Unlock()
			return nil, errDNS
		}
		query, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		p = &pending{done: make(chan struct{}), cancel: cancel}
		r.flights[host] = p
		go r.fill(query, host, p)
	}
	p.waiters++
	r.mu.Unlock()

	select {
	case <-p.done:
		return p.ips, p.err
	case <-ctx.Done():
		r.mu.Lock()
		p.waiters--
		if p.waiters == 0 && r.flights[host] == p {
			delete(r.flights, host)
			p.cancel()
		}
		r.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (r *Resolver) fill(ctx context.Context, host string, p *pending) {
	defer p.cancel()
	ips, ttl, err := r.lookup(ctx, host)
	ips = publicOnly(ips)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.flights[host] != p {
		return
	}
	delete(r.flights, host)
	defer close(p.done)
	if err != nil || len(ips) == 0 {
		p.err = errDNS
		return
	}
	ips = dialOrder(ips, netip.Addr{})
	p.ips = ips
	if ttl <= 0 {
		return
	}
	if len(r.cache) >= maxCache {
		for k := range r.cache {
			delete(r.cache, k)
			break
		}
	}
	r.cache[host] = entry{ips, time.Now().Add(min(ttl, 2*time.Minute))}
}

// WithLookup uses a caller-selected encrypted resolver with the usual public
// address validation, timeouts, shared queries and cache.
func WithLookup(lookup func(context.Context, string) ([]netip.Addr, time.Duration, error)) *Resolver {
	r := New(true)
	if lookup != nil {
		r.lookup = lookup
	}
	return r
}

func connectRequest(host string) *http.Request {
	target := net.JoinHostPort(host, "443")
	return &http.Request{Method: http.MethodConnect, Host: target, URL: &url.URL{Scheme: "https", Host: target}}
}

// UsesProxy consults HTTPS_PROXY and NO_PROXY for this particular host.
func UsesProxy(host string) bool {
	proxy, err := http.ProxyFromEnvironment(connectRequest(strings.ToLower(host)))
	return err != nil || proxy != nil
}
