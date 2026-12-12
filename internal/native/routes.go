package native

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/netguard"
	"github.com/byShadow64/volna/internal/resolver"
)

func providerDialer(route dnsroute.Route) dialer {
	return resolver.WithLookup(route.Lookup)
}

// SetDNS installs a snapshot independently from the current browser profile.
// A nil or empty plan removes all category overrides.
func (h *Hub) SetDNS(plan catalog.Plan) error {
	if h.familyDialer != nil {
		return errAIMode
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("Локальная служба завершена")
	}
	next := maps.Clone(plan)
	if err := next.Validate(); err != nil {
		return err
	}
	// A resolver owns its DNS cache and pending queries. Share them only
	// when both the primary and the optional backup provider match.
	dialers := make(map[dnsroute.Route]dialer)
	for _, result := range next {
		route := dnsroute.Route{Primary: result.Provider, Backup: result.Backup}
		if _, ok := dialers[route]; ok {
			continue
		}
		if d, ok := h.dnsDialers[route]; ok {
			dialers[route] = d
		} else {
			dialers[route] = h.newDNSDialer(route)
		}
	}
	h.dns, h.dnsDialers = next, dialers
	h.rebuildLocked()
	return nil
}

// RoutedHosts returns a private copy of all active PAC proxy suffixes.
func (h *Hub) RoutedHosts() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return slices.Clone(h.routes.routed)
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
	return slices.Clone(h.routes.direct)
}

func (h *Hub) directLocked() []string {
	hosts := []string{} // PAC needs an array, even when empty.
	if h.current != nil {
		for _, domain := range h.current.direct {
			if h.dns.Route(domain).Primary == "" {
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

// The table and its PAC are immutable after publication. Build them only
// when the active profile or category plan changes, never per connection.
type routingTable struct {
	routed, direct []string
	pac            []byte
	destinations   map[string]destination
}

type destination struct {
	exact    bool
	provider string
	split    bool
	dial     dialer
}

func (h *Hub) rebuildLocked() {
	table := routingTable{routed: h.routedLocked(), direct: h.directLocked()}
	if len(table.routed) > 0 {
		var exact map[string]bool
		if h.current != nil {
			exact = h.current.exact
		}
		table.pac = buildPAC(h.addr, table.routed, table.direct, exact)
		table.destinations = make(map[string]destination, len(table.routed))
		for _, domain := range table.routed {
			route := h.dns.Route(domain)
			d := destination{provider: route.Primary, exact: exact[domain]}
			if h.current != nil {
				d.dial = h.current.dialerFor(domain)
				d.split = d.dial != nil && h.familyDialer == nil
			}
			if d.provider != "" {
				d.dial = h.dnsDialers[route]
			}
			table.destinations[domain] = d
		}
	}
	h.routes = table
	// A backup-only change affects future DNS lookups, not an active stream.
	for l, cancel := range h.active {
		// An unsplit system-DNS tunnel has the same policy flags as
		// an absent route. Removing its dialer must still close it.
		if next, dial := table.lookup(l.host); dial == nil || next != l.policy {
			cancel()
		}
	}
}

// Look up whole DNS labels only. "notyoutube.com" must not match "youtube.com".
func (t *routingTable) lookup(host string) (policy, dialer) {
	for name := host; name != ""; {
		if d, ok := t.destinations[name]; ok && (!d.exact || host == name) {
			return policy{host: host, provider: d.provider, split: d.split}, d.dial
		}
		_, name, _ = strings.Cut(name, ".")
	}
	return policy{host: host}, nil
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
	p, dial := h.routes.lookup(strings.ToLower(host))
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
	h.tunnels.Add(1)
	return l, 0
}

func (h *Hub) release(l *lease) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.active[l]()
	delete(h.active, l)
	<-h.slots
	h.tunnels.Done()
}
