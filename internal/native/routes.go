package native

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/netguard"
	"github.com/byShadow64/volna/internal/resolver"
)

func providerDialer(provider string) dialer {
	return resolver.WithLookup(func(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
		return dnsroute.Lookup(ctx, provider, host)
	})
}

// SetDNS installs a snapshot independently from the current browser profile.
// A nil or empty plan removes all category overrides.
func (h *Hub) SetDNS(plan catalog.Plan) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("Локальная служба завершена")
	}
	next := maps.Clone(plan)
	if len(next) > 0 {
		choices := make(map[string]string, len(next))
		for category, result := range next {
			if result.Provider == "auto" {
				return errors.New("Сначала завершите подбор DNS")
			}
			choices[category] = result.Provider
		}
		if err := catalog.Validate(choices); err != nil {
			return err
		}
	}
	dialers := make(map[string]dialer)
	for _, result := range next {
		id := result.Provider
		if _, ok := dialers[id]; ok {
			continue
		}
		if d, ok := h.dnsDialers[id]; ok {
			dialers[id] = d
		} else {
			dialers[id] = h.newDNSDialer(id)
		}
	}
	h.dns, h.dnsDialers = next, dialers
	h.cancelChangedLocked()
	return nil
}

// RoutedHosts returns a private copy of all active PAC proxy suffixes.
func (h *Hub) RoutedHosts() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.routedLocked()
}

func (h *Hub) routedLocked() []string {
	var hosts []string
	if h.current != nil {
		hosts = slices.Clone(h.current.domains)
	}
	for _, domain := range h.dns.Domains() {
		if !slices.Contains(hosts, domain) {
			hosts = append(hosts, domain)
		}
	}
	return hosts
}

// DirectHosts returns the generated profile's explicit bypasses except for
// domains where a DNS override takes precedence.
func (h *Hub) DirectHosts() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.directLocked()
}

func (h *Hub) directLocked() []string {
	hosts := []string{} // PAC needs an array, even when empty.
	if h.current != nil {
		for _, domain := range h.current.direct {
			if h.dns.Provider(domain) == "" {
				hosts = append(hosts, domain)
			}
		}
	}
	return hosts
}

type policy struct {
	host     string
	provider string
	split    bool
}

type lease struct {
	policy
	ctx  context.Context
	dial dialer
}

func (h *Hub) policyLocked(host string) (policy, dialer) {
	p := policy{host: host, provider: h.dns.Provider(host)}
	var d dialer
	if h.current != nil {
		d = h.current.dialerFor(host)
		p.split = d != nil
	}
	if p.provider != "" {
		d = h.dnsDialers[p.provider]
	}
	return p, d
}

// Do not disturb live streams whose DNS provider and TLS mode are unchanged.
func (h *Hub) cancelChangedLocked() {
	for l, cancel := range h.active {
		if next, _ := h.policyLocked(l.host); next != l.policy {
			cancel()
		}
	}
}

// Decide and register under one lock so even an in-flight dial is cancelled
// if its route changes while CONNECT is being established.
func (h *Hub) reserve(r *http.Request) (*lease, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current == nil && len(h.dns) == 0 {
		return nil, http.StatusServiceUnavailable
	}
	host, port, err := net.SplitHostPort(r.Host)
	if r.Method != http.MethodConnect || err != nil || port != "443" || !netguard.ValidName(host) ||
		r.URL.Host != r.Host || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		return nil, http.StatusForbidden
	}
	p, dial := h.policyLocked(strings.ToLower(host))
	if dial == nil {
		return nil, http.StatusForbidden
	}
	select {
	case h.slots <- struct{}{}:
	default:
		return nil, http.StatusServiceUnavailable
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &lease{policy: p, ctx: ctx, dial: dial}
	h.active[l] = cancel
	return l, 0
}

func (h *Hub) release(l *lease) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.active[l]()
	delete(h.active, l)
	<-h.slots
}
