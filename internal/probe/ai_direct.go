package probe

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/byShadow64/volna/internal/netguard"
)

type FamilyCheck struct {
	Ms        int    `json:"ms"`
	Successes int    `json:"successes"`
	Attempts  int    `json:"attempts"`
	Problem   string `json:"problem,omitempty"`
}

func familyCheck(r Result) *FamilyCheck {
	return &FamilyCheck{Ms: r.Ms, Successes: r.Successes, Attempts: r.Attempts, Problem: r.Problem}
}

// CheckAIDirect compares two independent requests per family and site.
// Interactive pages are a fallback for the browser, never a successful check.
func CheckAIDirect(ctx context.Context) (Report, map[string]string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var dialer net.Dialer
	v4 := directTransport("tcp4", net.DefaultResolver.LookupNetIP, dialer.DialContext)
	v6 := directTransport("tcp6", net.DefaultResolver.LookupNetIP, dialer.DialContext)
	defer v4.CloseIdleConnections()
	defer v6.CloseIdleConnections()
	return checkAIDirect(ctx, v4, v6)
}

type lookupFunc func(context.Context, string, string) ([]netip.Addr, error)

func directTransport(family string, lookup lookupFunc, dial dialFunc) *http.Transport {
	tr := newTransport()
	tr.Proxy = nil // The coordinator excludes proxied sites before DNS.
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil || network != "tcp" || port != "443" || (family != "tcp4" && family != "tcp6") ||
			!slices.ContainsFunc(targets, func(t endpoint) bool { return t.service == "ai" && t.host == host }) {
			return nil, net.InvalidAddrError("unexpected AI destination")
		}
		// net/http dials can outlive a request. Bound DNS and TCP together.
		ctx, cancel := context.WithTimeout(ctx, probeTimeout)
		defer cancel()
		query := "ip4"
		if family == "tcp6" {
			query = "ip6"
		}
		ips, err := lookup(ctx, query, host+".")
		if err != nil {
			return nil, err
		}
		// The browser resolver can use up to three addresses of one
		// family. A single refused TCP connection need not rule it out.
		var addrs []netip.Addr
		for _, ip := range ips {
			if !netguard.Public(ip) || ip.Unmap().Is4() != (family == "tcp4") || slices.Contains(addrs, ip.Unmap()) {
				continue
			}
			addrs = append(addrs, ip.Unmap())
			if len(addrs) == 3 {
				break
			}
		}
		if len(addrs) == 0 {
			return nil, &net.DNSError{Name: host, IsNotFound: true, Err: "no public address"}
		}
		for i, ip := range addrs {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			// Share the original deadline. Only retry a socket failure,
			// never a TLS error or an HTTP response.
			budget := probeTimeout
			if i+1 < len(addrs) {
				budget = 1500 * time.Millisecond
			}
			attempt, stop := context.WithTimeout(ctx, budget)
			conn, dialErr := dial(attempt, family, netip.AddrPortFrom(ip, 443).String())
			stop()
			if dialErr == nil {
				return conn, nil
			}
			err = dialErr
		}
		return nil, err
	}
	return tr
}

// These targets are fixed ASCII hostnames on 443. Match NO_PROXY at domain
// boundaries before resolution. A proxy value, even a malformed one, must
// prevent direct access unless the site is explicitly excluded.
func proxyRequired(host string) bool {
	if os.Getenv("HTTP_PROXY") == "" && os.Getenv("http_proxy") == "" &&
		os.Getenv("HTTPS_PROXY") == "" && os.Getenv("https_proxy") == "" {
		return false
	}
	exclusions := os.Getenv("NO_PROXY")
	if exclusions == "" {
		exclusions = os.Getenv("no_proxy")
	}
	for _, rule := range strings.Split(exclusions, ",") {
		rule = strings.ToLower(strings.TrimSpace(rule))
		if rule == "*" {
			return false
		}
		name, port, explicit := strings.Cut(rule, ":")
		if name == "" || (explicit && port != "443") {
			continue
		}
		if strings.HasPrefix(name, "*.") {
			name = name[1:]
		}
		if strings.HasPrefix(name, ".") {
			if strings.HasSuffix(host, name) {
				return false
			}
		} else if host == name || strings.HasSuffix(host, "."+name) {
			return false
		}
	}
	return true
}

func checkAIDirect(ctx context.Context, v4, v6 http.RoundTripper) (Report, map[string]string) {
	clients := [2]*http.Client{probeClient(v4), probeClient(v6)}
	var sites []endpoint
	for _, target := range targets {
		if target.service == "ai" {
			sites = append(sites, target)
		}
	}
	rows := make([]Result, len(sites))
	pairs := make([][2]directResult, len(sites))
	var wg sync.WaitGroup
	for i, site := range sites {
		if proxyRequired(site.host) {
			rows[i] = Result{Service: site.service, Host: site.host, Problem: "proxy",
				Detail: "Для сайта задан прокси. Прямая проверка пропущена."}
			continue
		}
		for j, client := range clients {
			wg.Add(1)
			go func() {
				defer wg.Done()
				pairs[i][j] = directOutcome(measure(ctx, client, site, 2))
			}()
		}
	}
	wg.Wait()
	families := make(map[string]string)
	if ctx.Err() != nil {
		return Report{Results: []Result{}}, families
	}
	for i, pair := range pairs {
		if rows[i].Problem == "proxy" {
			continue
		}
		best, family := pair[0], "tcp4"
		if pair[1].better(best) {
			best, family = pair[1], "tcp6"
		}
		rows[i] = best.row
		rows[i].IPv4 = familyCheck(pair[0].row)
		rows[i].IPv6 = familyCheck(pair[1].row)
		if best.available {
			families[best.row.Host] = family
		}
	}
	return summarize(rows), families
}

type directResult struct {
	row       Result
	available bool
}

// Show the failure that prevented selecting this route. A later sign-in
// prompt cannot erase an earlier interruption or geographic restriction.
func directOutcome(row Result, failures []issue) directResult {
	if row.Problem == region.code {
		return directResult{row: row}
	}
	for i := len(failures) - 1; i >= 0; i-- {
		f := failures[i]
		if f != login && f != challenge {
			row.Problem = f.code
			row.Detail = resultDetail(row.Successes, row.Attempts, f)
			return directResult{row: row}
		}
	}
	return directResult{row: row, available: row.Attempts == 2}
}

func (d directResult) priority() int {
	switch {
	case d.row.OK:
		return 6
	case d.available && d.row.Problem == "login":
		return 5
	case d.available:
		return 4
	case d.row.Problem == "region":
		return 3
	case d.row.Problem == "dns":
		return 0
	case d.row.Problem == "network" || d.row.Problem == "timeout":
		return 1
	default:
		return 2
	}
}

func (d directResult) better(other directResult) bool {
	if d.priority() != other.priority() {
		return d.priority() > other.priority()
	}
	a, b := d.row, other.row
	if a.Successes != b.Successes {
		return a.Successes > b.Successes
	}
	if slow, fast := max(a.TailMs, b.TailMs), min(a.TailMs, b.TailMs); slow-fast >= max(100, fast/5) {
		return a.TailMs < b.TailMs
	}
	return a.Ms < b.Ms
}
