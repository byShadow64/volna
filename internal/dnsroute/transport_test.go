package dnsroute

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/netguard"
	dns "golang.org/x/net/dns/dnsmessage"
)

func TestBootstrapRecords(t *testing.T) {
	want := []string{"google", "cloudflare", "quad9", "adguard", "mullvad", "controld", "digiges", "libredns", "uncensored", "dns4eu", "cznic", "dnssb", "gcore", "ffmuc"}
	ids, all := AutomaticProviders(), Providers()
	if !slices.Equal(ids, want) || len(all) != len(providers) || len(all) != len(Directory()) || len(all) <= len(ids) {
		t.Fatal(ids, all)
	}
	ids[0] = "changed"
	all[0] = "changed"
	view := Directory()
	view[0].Name = "changed"
	if !slices.Equal(AutomaticProviders(), want) || Providers()[0] != "google" || Directory()[0].Name != "Google" || Automatic("unknown") {
		t.Fatal("provider order was mutable")
	}
	seen := map[netip.Addr]string{}
	hosts := map[string]bool{}
	for i, d := range Directory() {
		id := d.ID
		if id != Providers()[i] || id == "" || d.Name == "" || d.Manual != !slices.Contains(want, id) || d.Manual == Automatic(id) || d.Manual != (d.Kind != "") ||
			!slices.Contains([]string{"", "manual", "filter", "smart"}, d.Kind) {
			t.Fatal(d)
		}
		u, err := url.Parse(providers[id])
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" || u.Path == "" {
			t.Fatal(id, u, err)
		}
		hosts[u.Host] = true
		ips := bootstrap[u.Host]
		if len(ips) == 0 || !ips[0].Is4() || (!d.Manual && (len(ips) < 2 || !ips[1].Is6())) {
			t.Fatal(id, ips)
		}
		for j, ip := range ips {
			if !netguard.Public(ip) || slices.Contains(ips[:j], ip) || seen[ip] != "" && seen[ip] != u.Host {
				t.Fatal(id, ip)
			}
			seen[ip] = u.Host
		}
		if d.Manual && ((Route{Primary: id, Backup: "google"}).valid() || (Route{Primary: "google", Backup: id}).valid()) {
			t.Fatal("explicit choice entered an automatic pair", id)
		}
		if !(Route{Primary: id}).valid() {
			t.Fatal("invalid manual provider", id)
		}
		cfg := tlsDialer(u.Host).Config
		if cfg.ServerName != u.Host || cfg.InsecureSkipVerify || cfg.MinVersion < tls.VersionTLS12 {
			t.Fatal(id, "missing TLS verification")
		}
	}
	if len(hosts) != len(bootstrap) {
		t.Fatal("unreferenced bootstrap host")
	}
}

func TestResolverProxyPolicy(t *testing.T) {
	for _, id := range Providers() {
		t.Run(id, func(t *testing.T) {
			target := providers[id]
			transport := newProviderTransport()
			var direct, proxied int
			transport.direct = roundTrip(func(req *http.Request) (*http.Response, error) {
				direct++
				if req.URL.String() != target {
					t.Fatal(req.URL)
				}
				return nil, errDNS
			})
			transport.proxied = roundTrip(func(req *http.Request) (*http.Response, error) {
				proxied++
				if req.URL.String() != target {
					t.Fatal(req.URL)
				}
				return nil, errDNS
			})
			req, _ := http.NewRequestWithContext(t.Context(), "POST", target, nil)
			transport.selectProxy = http.ProxyURL(&url.URL{Scheme: "https", Host: "proxy.example"})
			if _, err := transport.RoundTrip(req); err != errDNS || proxied != 1 || direct != 0 {
				t.Fatal(err, proxied, direct)
			}
			transport.selectProxy = func(*http.Request) (*url.URL, error) { return nil, errProvider }
			if _, err := transport.RoundTrip(req); err != errProvider || proxied != 1 || direct != 0 {
				t.Fatal(err, proxied, direct)
			}
			transport.selectProxy = http.ProxyURL(nil)
			if _, err := transport.RoundTrip(req); err != errDNS || proxied != 1 || direct != 1 {
				t.Fatal(err, proxied, direct)
			}
		})
	}
}

func TestProviderVerifiedTLS(t *testing.T) {
	// Only the loopback test server is contacted. Its certificate is trusted
	// explicitly for this test but cannot authenticate any real DoH service.
	s := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer s.Close()
	cert := s.Certificate()
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	for _, host := range []string{cert.DNSNames[0], "dns.google"} {
		d := tlsDialer(host)
		d.Config.RootCAs = pool
		conn, err := d.DialContext(ctx, "tcp", s.Listener.Addr().String())
		if conn != nil {
			conn.Close()
		}
		if host == "dns.google" {
			var mismatch x509.HostnameError
			if !errors.As(err, &mismatch) {
				t.Fatalf("expected name rejection: %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestProviderConnections(t *testing.T) {
	for host, ips := range bootstrap {
		var attempts atomic.Int32
		got, err := dialProvider(t.Context(), host+":443", func(ctx context.Context, name string, ip netip.Addr) (net.Conn, error) {
			attempts.Add(1)
			if name != host || !slices.Contains(ips, ip) {
				t.Error("wrong bootstrap", name, ip)
			}
			if ip != ips[len(ips)-1] {
				return nil, errDNS
			}
			a, b := net.Pipe()
			b.Close()
			return a, nil
		})
		if err != nil || got == nil || int(attempts.Load()) != len(ips) {
			t.Fatalf("%s %d attempts, %v", host, attempts.Load(), err)
		}
		got.Close()
	}
	for _, addr := range []string{"dns.google:80", "unknown.example:443", "8.8.8.8:443"} {
		if _, err := dialProvider(t.Context(), addr, nil); err != errProvider {
			t.Fatal(addr, err)
		}
	}
}

func TestProviderCanceledExchangeStopsTLS(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	transport := newProviderTransport()
	transport.selectProxy = http.ProxyURL(nil)
	var first atomic.Bool
	transport.direct = directTransport(func(ctx context.Context, _ string, _ netip.Addr) (net.Conn, error) {
		if first.CompareAndSwap(false, true) {
			close(started)
			defer close(stopped)
		}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		q := question("discord.com", dns.TypeA)
		_, err := exchange(ctx, &http.Client{Transport: transport}, "google", q)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no TLS dial")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("TLS connection attempts outlived DNS request")
	}
}

func TestProviderDelayedFallbackClosesLoser(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	slow, peer := net.Pipe()
	defer peer.Close()
	selectIP := bootstrap["dns.mullvad.net"]
	used := make(chan netip.Addr, 2)
	conn, err := dialProvider(ctx, "dns.mullvad.net:443", func(ctx context.Context, _ string, ip netip.Addr) (net.Conn, error) {
		used <- ip
		if ip == selectIP[0] {
			// A late TCP success concurrently with cancellation must be closed.
			<-ctx.Done()
			return slow, nil
		}
		a, b := net.Pipe()
		b.Close()
		return a, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if <-used != selectIP[0] || <-used != selectIP[1] {
		t.Fatal("IPv6 fallback not used")
	}
	peer.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("leaked losing connection", err)
	}
}

// Keep the real DoH client and wire format. Only the TLS endpoint and
// trust anchor change. The server can simulate a dropped connection.
func localProvider(t *testing.T, version int, onQuery func()) *http.Client {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q dns.Message
		body, err := io.ReadAll(r.Body)
		if err != nil || q.Unpack(body) != nil || len(q.Questions) != 1 || r.ProtoMajor != version || r.Host != "freedns.controld.com" || r.URL.Path != "/p0" || r.Method != "POST" {
			t.Error("unexpected request", r.Host, r.Method, r.URL.Path, r.Proto, err)
			http.Error(w, "invalid", 400)
			return
		}
		if _, present := r.Header["Idempotency-Key"]; present || q.ID != 0 {
			t.Error("internal retry marker or client ID exposed")
		}
		if onQuery != nil {
			onQuery()
		}
		q.Response = true
		if q.Questions[0].Type == dns.TypeA {
			q.Answers = []dns.Resource{resource(q.Questions[0].Name, 90, &dns.AResource{A: [4]byte{8, 8, 8, 8}})}
		}
		out, err := q.Pack()
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", wireType)
		w.Write(out)
	}))
	s.EnableHTTP2 = version == 2
	s.StartTLS()
	t.Cleanup(s.Close)
	cert := s.Certificate()
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	tr := newProviderTransport()
	tr.selectProxy = http.ProxyURL(nil)
	direct := directTransport(func(ctx context.Context, host string, ip netip.Addr) (net.Conn, error) {
		if host != "freedns.controld.com" || !slices.Contains(bootstrap[host], ip) {
			return nil, errProvider
		}
		d := tlsDialer(cert.DNSNames[0])
		d.Config.RootCAs = pool
		return d.DialContext(ctx, "tcp", s.Listener.Addr().String())
	})
	t.Cleanup(direct.CloseIdleConnections)
	tr.direct = direct
	return &http.Client{Transport: tr}
}

func TestProviderHTTP2(t *testing.T) {
	c := localProvider(t, 2, nil)
	for range 2 {
		start := time.Now()
		ips, ttl, err := lookup(t.Context(), c, "controld", "discord.com")
		if err != nil || len(ips) != 1 || ips[0].String() != "8.8.8.8" || !validLife(start, ttl, 90*time.Second) {
			t.Fatal(ips, ttl, err)
		}
	}
}

// Synchronize the close with a POST sent over the previously successful
// HTTP/1.1 connection. A fresh socket that also fails must not trigger a loop.
func TestDoHReusedConnectionClosed(t *testing.T) {
	for _, dropFresh := range []bool{false, true} {
		var posts atomic.Int32
		c := localProvider(t, 1, func() {
			n := posts.Add(1)
			if n == 2 || n == 3 && dropFresh {
				panic(http.ErrAbortHandler)
			}
		})
		if _, err := exchange(t.Context(), c, "controld", question("example.com", dns.TypeA)); err != nil {
			t.Fatal(err)
		}
		q := question("example.org", dns.TypeA)
		q.ID++
		reply, err := exchange(t.Context(), c, "controld", q)
		if posts.Load() != 3 || (dropFresh && !errors.Is(err, errDNS)) ||
			(!dropFresh && (err != nil || reply.ID != q.ID || len(reply.Answers) != 1)) {
			t.Errorf("fresh failure=%t: %d DNS posts, %d answers, err %v", dropFresh, posts.Load(), len(reply.Answers), err)
		}
	}
}
