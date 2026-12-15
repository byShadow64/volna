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
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/byShadow64/volna/internal/dnsroute"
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
	ips          []netip.Addr
	expires      time.Time
	refreshAfter time.Time
	replaced     chan struct{} // closed when a cacheable answer adds a new address
	lastUsed     uint64
}

type pending struct {
	done     chan struct{}
	cancel   context.CancelFunc
	waiters  int
	refresh  bool
	previous entry
	answer   entry
	err      error
}

// Resolver has an independent bounded cache per browser session and DNS mode.
type Resolver struct {
	lookup  func(context.Context, string) ([]netip.Addr, time.Duration, error)
	dial    func(context.Context, string, string) (net.Conn, error)
	slots   chan struct{}
	network string
	secure  bool
	proxy   func(*http.Request) (*url.URL, error)

	mu       sync.Mutex
	cache    map[string]entry
	flights  map[string]*pending
	draining int // canceled lookups that have not returned yet
	access   uint64
}

// New selects either strict Google DNS-over-HTTPS (true) or system DNS (false).
// A failed encrypted lookup never falls back to system DNS.
func New(secure bool) *Resolver {
	r := systemResolver("tcp", "ip")
	if secure {
		r.secure = true
		r.lookup = func(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
			return dnsroute.Lookup(ctx, "google", host)
		}
	}
	return r
}

// WithFamily resolves and dials only the selected family using system DNS.
// An explicit proxy would own DNS and could choose a different family.
func WithFamily(ipv6 bool) *Resolver {
	if ipv6 {
		return systemResolver("tcp6", "ip6")
	}
	return systemResolver("tcp4", "ip4")
}

func systemResolver(network, family string) *Resolver {
	return &Resolver{
		network: network, proxy: http.ProxyFromEnvironment,
		slots:   make(chan struct{}, 64),
		cache:   make(map[string]entry),
		flights: make(map[string]*pending),
		dial:    (&net.Dialer{Timeout: 1500 * time.Millisecond}).DialContext,
		lookup: func(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
			// Use an absolute name to avoid DNS search-suffix expansion.
			ips, err := net.DefaultResolver.LookupNetIP(ctx, family, host+".")
			return ips, 15 * time.Second, err
		},
	}
}

// Dial always targets TCP port 443. Direct dials receive validated address
// literals. An explicit HTTPS proxy instead owns DNS resolution for its tunnel.
func (r *Resolver) Dial(ctx context.Context, hostname string) (net.Conn, error) {
	if !netguard.ValidName(hostname) {
		return nil, errDNS
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	host := strings.ToLower(hostname)
	req := connectRequest(host)
	proxy, err := r.proxy(req)
	if err != nil || proxy != nil && r.network != "tcp" {
		return nil, errProxy
	}
	if proxy != nil {
		conn, err := r.tunnel(ctx, proxy, req)
		// A tab can close while the proxy replies or while the tunnel
		// clears its handshake deadline, after its close hook is disarmed.
		if canceled := ctx.Err(); canceled != nil {
			if conn != nil {
				conn.Close()
			}
			return nil, canceled
		}
		return conn, err
	}
	answer, canRefresh, err := r.resolve(ctx, host, nil)
	if err != nil {
		return nil, err
	}
	return r.race(ctx, host, answer, canRefresh)
}

func (r *Resolver) race(ctx context.Context, host string, answer entry, canRefresh bool) (net.Conn, error) {
	// Stagger candidates within each family too. Limit each connection
	// to two simultaneous attempts and share the global dial budget.
	results := make(chan attempt)
	remaining := answer.ips
	active := 0
	var fallback <-chan time.Time
	for ctx.Err() == nil {
		var fresh entry
		if active == 0 && len(remaining) == 0 {
			if !canRefresh {
				return nil, errDial
			}
			// Only a cache hit can initiate an early refresh. Use the same
			// resolver and keep the original connection deadline.
			var err error
			fresh, _, err = r.resolve(ctx, host, answer.ips)
			if err != nil {
				return nil, err
			}
		} else {
			// Only count attempts that have a shared dial slot. While
			// queued, we can still follow DNS changes without spawning a
			// goroutine for every candidate or canceling a live attempt.
			var slots chan struct{}
			if active < 2 && len(remaining) > 0 && fallback == nil {
				slots = r.slots
			}
			select {
			case slots <- struct{}{}:
				// A slot and a replacement can become ready together.
				// Drop unstarted, superseded addresses (RFC 8305 §6).
				select {
				case <-answer.replaced:
					<-slots
				default:
					go r.connect(ctx, remaining[0], answer.ips, results)
					remaining = remaining[1:]
					active++
					if active < 2 && len(remaining) > 0 {
						fallback = time.After(dialDelay(ctx))
					}
					continue
				}
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-fallback:
				fallback = nil
				continue
			case result := <-results:
				active--
				fallback = nil
				if result.conn == nil {
					continue // A refusal frees a slot immediately.
				}
				if err := ctx.Err(); err != nil {
					result.conn.Close()
					return nil, err
				}
				if result.ip != result.order[0] {
					r.prefer(host, result.order, result.ip)
				}
				return result.conn, nil
			case <-answer.replaced:
			}
			// Another request refreshed this host. Let started TCP attempts
			// finish. Never initiate DNS from this notification.
			r.mu.Lock()
			fresh = r.cache[host]
			r.mu.Unlock()
			if !time.Now().Before(fresh.expires) {
				answer.replaced = nil
				continue
			}
		}
		fallback = nil
		// A dial may follow one newer answer at most. Only try addresses
		// not yet started, even if the answer contains overlapping records.
		tried := answer.ips[:len(answer.ips)-len(remaining)]
		remaining = slices.DeleteFunc(slices.Clone(fresh.ips), func(ip netip.Addr) bool {
			return slices.Contains(tried, ip)
		})
		answer, canRefresh = fresh, false
		answer.replaced = nil
	}
	return nil, ctx.Err()
}

// Start the stagger when the first attempt actually starts. Leave time
// for the second even if DNS and queueing consumed most of the deadline.
func dialDelay(ctx context.Context) time.Duration {
	delay := 175 * time.Millisecond
	if deadline, ok := ctx.Deadline(); ok {
		delay = max(10*time.Millisecond, min(delay, time.Until(deadline)/2))
	}
	return delay
}

type attempt struct {
	ip    netip.Addr
	order []netip.Addr
	conn  net.Conn
}

// The coordinator has reserved one shared slot for this attempt.
func (r *Resolver) connect(ctx context.Context, ip netip.Addr, order []netip.Addr, results chan<- attempt) {
	conn, err := r.dial(ctx, r.network, net.JoinHostPort(ip.String(), "443"))
	<-r.slots
	if err != nil {
		conn = nil
	}
	select {
	case results <- attempt{ip, order, conn}:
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

// Share the DNS query, but cancel it promptly if all waiters have left.
// Only a cache hit can trigger an early refresh. If another dial replaced
// the failed entry first, use that newer answer or join its pending query.
func (r *Resolver) resolve(ctx context.Context, host string, failed []netip.Addr) (entry, bool, error) {
	if err := ctx.Err(); err != nil {
		return entry{}, false, err
	}
	r.mu.Lock()
	now := time.Now()
	p := r.flights[host]
	// Join an active refresh, but keep the original entry until it completes.
	// Admission pressure or cancellation by the last waiter must not evict a
	// still-live answer or detach its replacement notification.
	if p == nil {
		cached, ok := r.cache[host]
		if ok && now.Before(cached.expires) && (len(failed) == 0 || &failed[0] != &cached.ips[0]) {
			r.access++
			cached.lastUsed = r.access
			r.cache[host] = cached
			r.mu.Unlock()
			return cached, !now.Before(cached.refreshAfter), nil
		}
		if len(r.flights)+r.draining >= maxLookups {
			r.mu.Unlock()
			return entry{}, false, errDNS
		}
		query, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		p = &pending{done: make(chan struct{}), cancel: cancel, refresh: len(failed) != 0, previous: cached}
		r.flights[host] = p
		go r.fill(query, host, p)
	}
	p.waiters++
	r.mu.Unlock()

	select {
	case <-p.done:
		return p.answer, false, p.err
	case <-ctx.Done():
		r.mu.Lock()
		p.waiters--
		if p.waiters == 0 && r.flights[host] == p {
			// Don't let a new request join an abandoned lookup. Keep its
			// admission slot until the old resolver actually exits.
			delete(r.flights, host)
			r.draining++
			p.cancel()
		}
		r.mu.Unlock()
		return entry{}, false, ctx.Err()
	}
}

func (r *Resolver) fill(ctx context.Context, host string, p *pending) {
	defer p.cancel()
	ips, ttl, err := r.lookup(ctx, host)
	ips = publicOnly(ips)
	if r.network != "tcp" {
		// Check after Unmap, including IPv4-mapped AAAA responses.
		ips = slices.DeleteFunc(ips, func(ip netip.Addr) bool { return ip.Is6() != (r.network == "tcp6") })
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.flights[host] != p {
		r.draining--
		return
	}
	delete(r.flights, host)
	defer close(p.done)
	if p.refresh {
		// A completed refresh supersedes the old answer even when its
		// replacement fails validation or has zero lifetime.
		delete(r.cache, host)
	}
	if err != nil || ctx.Err() != nil || len(ips) == 0 {
		p.err = errDNS
		return
	}
	ips = dialOrder(ips, netip.Addr{})
	p.answer.ips = ips
	if ttl <= 0 {
		return
	}
	now := time.Now()
	if _, replacing := r.cache[host]; !replacing && len(r.cache) >= maxCache {
		// Prefer expired records, then the least recently used name.
		// This scan runs on cache pressure only and touches at most 128 entries.
		evict := ""
		for name, item := range r.cache {
			if !now.Before(item.expires) {
				evict = name
				break
			}
			if evict == "" || item.lastUsed < r.cache[evict].lastUsed {
				evict = name
			}
		}
		delete(r.cache, evict)
	}
	r.access++
	cached := entry{ips: ips, expires: now.Add(min(ttl, 2*time.Minute)), lastUsed: r.access}
	// DNS ordering can rotate on every response. Reuse the notification
	// until a new endpoint appears, preserving the normal fallback delay.
	cached.replaced = p.previous.replaced
	if cached.replaced == nil || slices.ContainsFunc(ips, func(ip netip.Addr) bool {
		return !slices.Contains(p.previous.ips, ip)
	}) {
		cached.replaced = make(chan struct{})
	}
	if p.refresh {
		// Limit DNS traffic during an outage without extending the TTL.
		cached.refreshAfter = now.Add(5 * time.Second)
	}
	r.cache[host] = cached
	p.answer = cached
	if p.previous.replaced != nil && cached.replaced != p.previous.replaced {
		close(p.previous.replaced)
	}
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
