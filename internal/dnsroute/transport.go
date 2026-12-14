package dnsroute

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"sync"
	"time"
)

// Numeric destinations belong to the same service as the original HTTPS
// hostname. Alternate address families so a stalled route does not monopolize
// the query deadline. No service is contacted on behalf of another.
var bootstrap = map[string][]netip.Addr{
	"dns.google":                     addresses("8.8.8.8", "2001:4860:4860::8888", "8.8.4.4", "2001:4860:4860::8844"),
	"cloudflare-dns.com":             addresses("1.1.1.1", "2606:4700:4700::1111", "1.0.0.1", "2606:4700:4700::1001"),
	"dns.quad9.net":                  addresses("9.9.9.9", "2620:fe::fe", "149.112.112.112", "2620:fe::9"),
	"unfiltered.adguard-dns.com":     addresses("94.140.14.140", "2a10:50c0::1:ff", "94.140.14.141", "2a10:50c0::2:ff"),
	"dns.mullvad.net":                addresses("194.242.2.2", "2a07:e340::2"),
	"freedns.controld.com":           addresses("76.76.2.0", "2606:1a40::", "76.76.10.0", "2606:1a40:1::"),
	"dns.digitale-gesellschaft.ch":   addresses("185.95.218.42", "2a05:fc84::42", "185.95.218.43", "2a05:fc84::43"),
	"doh.libredns.gr":                addresses("116.202.176.26", "2a01:4f8:1c0c:8274::1"),
	"anycast.uncensoreddns.org":      addresses("91.239.100.100", "2001:67c:28a4::"),
	"unfiltered.joindns4.eu":         addresses("86.54.11.100", "2a13:1001::86:54:11:100", "86.54.11.200", "2a13:1001::86:54:11:200"),
	"odvr.nic.cz":                    addresses("193.17.47.1", "2001:148f:ffff::1", "185.43.135.1", "2001:148f:fffe::1"),
	"doh.sb":                         addresses("185.222.222.222", "2a09::", "45.11.45.11", "2a11::"),
	"gcoredns.com":                   addresses("95.85.95.85", "2a03:90c0:999d::1", "2.56.220.2", "2a03:90c0:9992::1"),
	"doh.ffmuc.net":                  addresses("185.150.99.255", "2001:678:ed0:f000::"),
	"dns.stormycloud.org":            addresses("23.128.248.2", "2602:fc05::2"),
	"private.canadianshield.cira.ca": addresses("149.112.121.10", "2620:10a:80bb::10", "149.112.122.10", "2620:10a:80bc::10"),
	"wikimedia-dns.org":              addresses("185.71.138.138", "2001:67c:930::1"),
	"common.dot.dns.yandex.net":      addresses("77.88.8.8", "2a02:6b8::feed:ff", "77.88.8.1", "2a02:6b8:0:1::feed:ff"),
	"doh.opendns.com":                addresses("146.112.41.2", "2620:119:fc::2"),
	"protective.joindns4.eu":         addresses("86.54.11.1", "2a13:1001::86:54:11:1", "86.54.11.201", "2a13:1001::86:54:11:201"),
	"dnsforge.de":                    addresses("49.12.67.122", "2a01:4f8:c013:29d::122", "91.99.154.175", "2a01:4f8:c010:8c35::175"),
	"dns.adguard-dns.com":            addresses("94.140.14.14", "2a10:50c0::ad1:ff", "94.140.15.15", "2a10:50c0::ad2:ff"),
	"family.adguard-dns.com":         addresses("94.140.14.15", "2a10:50c0::bad1:ff", "94.140.15.16", "2a10:50c0::bad2:ff"),
	"safe.dot.dns.yandex.net":        addresses("77.88.8.88", "2a02:6b8::feed:bad", "77.88.8.2", "2a02:6b8:0:1::feed:bad"),
	"family.dot.dns.yandex.net":      addresses("77.88.8.7", "2a02:6b8::feed:a11", "77.88.8.3", "2a02:6b8:0:1::feed:a11"),
	"doh.cleanbrowsing.org":          addresses("185.228.168.10", "185.228.168.168"),
	"geohide.ru":                     addresses("37.221.93.128", "37.221.93.141"),
	"eu.geohide.ru":                  addresses("5.175.161.3", "5.175.161.40"),
	"us.geohide.ru":                  addresses("192.255.159.240", "192.255.159.241"),
	"dns.malw.link":                  addresses("179.254.166.171", "2a12:bec4:1bb0:27dd::2", "164.5.224.81", "2a13:82c0:0:d::3"),
	"dns.comss.one":                  addresses("45.8.146.108", "45.8.146.110"),
	"dns.dns-ai.ru":                  addresses("46.29.165.153", "2a00:b700:3::1:96", "45.15.184.29", "2a12:5940:d4ef::2"),
	"dns.bezmezhau.com":              addresses("143.20.64.55"),
	"dnsdoh.art":                     addresses("194.180.189.33"),
	"dns.astracat.network":           addresses("135.106.217.200", "135.106.197.22"),
}

func addresses(ips ...string) []netip.Addr {
	out := make([]netip.Addr, len(ips))
	for i, ip := range ips {
		out[i] = netip.MustParseAddr(ip)
	}
	return out
}

type providerTransport struct {
	selectProxy     func(*http.Request) (*url.URL, error)
	direct, proxied http.RoundTripper
}

func newProviderTransport() *providerTransport {
	return &providerTransport{
		selectProxy: http.ProxyFromEnvironment,
		proxied:     http.DefaultTransport,
		direct:      directTransport(connectTLS),
	}
}

// net/http detaches pooled dials from their initiating request. Retain the
// request cancellation signal for pending TLS handshakes only.
type requestContextKey struct{}

func directTransport(dial tlsConnect) *http.Transport {
	recent := &tlsHistory{last: make(map[string]tlsWinner)}
	return &http.Transport{
		ForceAttemptHTTP2:      true,
		MaxConnsPerHost:        4,
		IdleConnTimeout:        90 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			request, ok := ctx.Value(requestContextKey{}).(context.Context)
			if !ok {
				return nil, errProvider
			}
			pending, cancel := context.WithCancel(request)
			defer cancel()
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
			return recent.connect(pending, addr, dial)
		},
	}
}

func (t *providerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.User != nil || len(bootstrap[req.URL.Host]) == 0 {
		return nil, errProvider
	}
	proxy, err := t.selectProxy(req)
	if err != nil {
		return nil, errProvider
	}
	if proxy != nil {
		// The environment selector already applied NO_PROXY. Reject userinfo
		// before net/http can send it with CONNECT. Never retry directly.
		if proxy.User != nil {
			return nil, errDNS
		}
		return t.proxied.RoundTrip(req)
	}
	ctx := context.WithValue(req.Context(), requestContextKey{}, req.Context())
	return t.direct.RoundTrip(req.WithContext(ctx))
}

func tlsDialer(host string) *tls.Dialer {
	return &tls.Dialer{Config: &tls.Config{
		ServerName: host, MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"},
	}}
}

func connectTLS(ctx context.Context, host string, ip netip.Addr) (net.Conn, error) {
	return tlsDialer(host).DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), "443"))
}

type tlsConnect func(context.Context, string, netip.Addr) (net.Conn, error)

type tlsWinner struct {
	ip      netip.Addr
	expires time.Time
}

// Each direct transport remembers at most one handshake winner per pinned
// provider. It changes only the order of the original bootstrap candidates.
type tlsHistory struct {
	mu   sync.Mutex
	last map[string]tlsWinner
}

func (h *tlsHistory) candidates(host string) []netip.Addr {
	ips := bootstrap[host]
	h.mu.Lock()
	winner := h.last[host]
	h.mu.Unlock()
	if time.Now().Before(winner.expires) {
		if i := slices.Index(ips, winner.ip); i > 0 {
			ips = slices.Clone(ips)
			copy(ips[1:i+1], ips[:i])
			ips[0] = winner.ip
			// Moving a secondary IPv4 endpoint to the front otherwise
			// places two IPv4 attempts ahead of every IPv6 endpoint.
			// Restore alternation in the shifted bootstrap list.
			for j := 1; j+1 < len(ips); j++ {
				if ips[j].Is4() == ips[j-1].Is4() {
					ips[j], ips[j+1] = ips[j+1], ips[j]
				}
			}
		}
	}
	return ips
}

// A standalone dial starts in bootstrap order without retaining preferences.
func dialProvider(ctx context.Context, addr string, dial tlsConnect) (net.Conn, error) {
	return new(tlsHistory).connect(ctx, addr, dial)
}

// Race complete, verified TLS handshakes. A successful TCP handshake alone is
// insufficient to select an endpoint. Only the winner receives the DNS query.
func (h *tlsHistory) connect(ctx context.Context, addr string, dial tlsConnect) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	ips := h.candidates(host)
	if err != nil || port != "443" || len(ips) == 0 {
		return nil, errProvider
	}
	// Keep all candidates under one deadline, including callers without a deadline.
	ctx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	type result struct {
		conn net.Conn
		ip   netip.Addr
	}
	results := make(chan result)
	active := 0
	for len(ips) > 0 || active > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(ips) > 0 {
			ip := ips[0]
			ips = ips[1:]
			active++
			go func() {
				conn, err := dial(ctx, host, ip)
				if err != nil {
					conn = nil
				}
				select {
				case results <- result{conn, ip}:
				case <-ctx.Done():
					if conn != nil {
						conn.Close()
					}
				}
			}()
		}
		var next <-chan time.Time
		if len(ips) > 0 {
			// A queued exchange can have less than one normal stagger
			// per endpoint left. Leave the final handshake a fair share.
			share := time.Until(deadline) / time.Duration(len(ips)+1)
			next = time.After(max(10*time.Millisecond, min(175*time.Millisecond, share)))
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-next:
		case winner := <-results:
			active--
			if conn := winner.conn; conn != nil {
				if err := ctx.Err(); err != nil {
					conn.Close()
					return nil, err
				}
				if h.last != nil {
					h.mu.Lock()
					h.last[host] = tlsWinner{winner.ip, time.Now().Add(time.Minute)}
					h.mu.Unlock()
				}
				return conn, nil
			}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, errDNS
}
