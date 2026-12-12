package probe

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func clearProxyEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
}

func TestAIDirectParallelRecheck(t *testing.T) {
	clearProxyEnv(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var mu sync.Mutex
	started := make(chan struct{})
	attempts := map[string]int{}
	transport := func(family string) roundTrip {
		return func(req *http.Request) (*http.Response, error) {
			key := family + "/" + req.URL.Host
			mu.Lock()
			attempts[key]++
			n := attempts[key]
			if len(attempts) == 10 && n == 1 {
				close(started)
			}
			mu.Unlock()
			// Nothing responds until both families have tried every site.
			select {
			case <-started:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			switch key {
			case "tcp4/chatgpt.com", "tcp6/claude.ai":
				return response(200, "text/html", "<title>Home</title>"), nil
			case "tcp6/chatgpt.com", "tcp6/gemini.google.com":
				return response(401, "", ""), nil
			case "tcp4/gemini.google.com", "tcp4/aistudio.google.com":
				return response(403, "text/html", "<title>Just a moment...</title>"), nil
			case "tcp6/aistudio.google.com":
				return nil, context.DeadlineExceeded
			case "tcp4/www.perplexity.ai":
				if n == 1 {
					return response(200, "text/html", "<p>Public</p>"), nil
				}
				return nil, errors.New("connection dropped")
			default:
				return response(403, "text/plain", "Not available in your country"), nil
			}
		}
	}
	got, routes := checkAIDirect(ctx, transport("tcp4"), transport("tcp6"))
	want := map[string]string{
		"chatgpt.com": "tcp4", "claude.ai": "tcp6",
		"gemini.google.com": "tcp6", "aistudio.google.com": "tcp4",
	}
	if got.Total != 5 || got.Passed != 2 || !maps.Equal(routes, want) || len(attempts) != 10 {
		t.Fatalf("report %+v, routes %v, attempts %v", got, routes, attempts)
	}
	if got.Results[0].IPv4.Successes != 2 || got.Results[0].IPv6.Problem != "login" ||
		got.Results[1].IPv4.Problem != "region" || got.Results[1].IPv6.Successes != 2 ||
		got.Results[4].IPv4.Successes != 1 || got.Results[4].IPv4.Attempts != 2 {
		t.Fatal("missing comparison between the two families")
	}
	for i, problem := range []string{"", "", "login", "challenge", "region"} {
		row := got.Results[i]
		if row.Host != Hosts()[4+i] || row.Service != "ai" || row.Attempts != 2 ||
			row.Problem != problem || row.OK != (problem == "") ||
			attempts["tcp4/"+row.Host] != 2 || attempts["tcp6/"+row.Host] != 2 {
			t.Errorf("unexpected result %+v", row)
		}
	}
}

func TestAIDirectRequiresTwoUsableReplies(t *testing.T) {
	clearProxyEnv(t)
	var calls atomic.Int32
	one := roundTrip(func(*http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return response(403, "text/plain", "Not available in your region"), nil
		}
		return response(401, "", ""), nil
	})
	// Use a single excluded host so the two replies have deterministic order.
	t.Setenv("HTTP_PROXY", "http://proxy.invalid")
	t.Setenv("NO_PROXY", "chatgpt.com")
	down := roundTrip(func(*http.Request) (*http.Response, error) {
		return nil, &net.DNSError{IsNotFound: true}
	})
	got, routes := checkAIDirect(t.Context(), one, down)
	if len(routes) != 0 || got.Passed != 0 || got.Total != 5 || calls.Load() != 2 {
		t.Fatalf("accepted region denial followed by a login: %+v, routes %v", got, routes)
	}
}

func TestAIDirectHonorsProxyBeforeAnyRequest(t *testing.T) {
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		t.Run(key, func(t *testing.T) {
			clearProxyEnv(t)
			t.Setenv(key, "http://private:secret@proxy.invalid:badport")
			t.Setenv("NO_PROXY", " CHATGPT.COM:443, claude.ai:80, *.Google.com, plexity.ai")
			var calls atomic.Int32
			tr := roundTrip(func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				if req.URL.Host == "claude.ai" || req.URL.Host == "www.perplexity.ai" {
					t.Errorf("attempted direct request to %s", req.URL.Host)
				}
				return response(200, "text/html", "<p>Home</p>"), nil
			})
			got, routes := checkAIDirect(t.Context(), tr, tr)
			if got.Total != 5 || got.Passed != 3 || len(routes) != 3 || calls.Load() != 12 {
				t.Fatalf("unexpected report %+v, routes %v", got, routes)
			}
			for _, i := range []int{1, 4} {
				row := got.Results[i]
				if row.Problem != "proxy" || row.Attempts != 0 || routes[row.Host] != "" ||
					strings.Contains(row.Detail, "secret") {
					t.Fatal(row)
				}
			}
			t.Setenv("NO_PROXY", "*")
			if proxyRequired("claude.ai") {
				t.Fatal("wildcard exclusion ignored")
			}
		})
	}
}

func TestDirectTransportPinsOnlyPublicAddressesOfRequestedFamily(t *testing.T) {
	unsafe := []netip.Addr{
		netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("100.64.1.1"),
		netip.MustParseAddr("10.1.2.3"), netip.MustParseAddr("169.254.169.254"),
		netip.MustParseAddr("::1"), netip.MustParseAddr("::ffff:192.168.1.1"),
		netip.MustParseAddr("fd00::1"), netip.MustParseAddr("2001:db8::1"),
	}
	v4, v6 := netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("2001:4860:4860::8888")
	for _, tc := range []struct {
		family, query  string
		ignore, accept netip.Addr
	}{
		{"tcp4", "ip4", v6, v4}, {"tcp6", "ip6", v4, v6},
	} {
		ips := append(unsafe, tc.ignore)
		lookups, dials := 0, 0
		stop := errors.New("test socket")
		tr := directTransport(tc.family, func(ctx context.Context, query, name string) ([]netip.Addr, error) {
			lookups++
			deadline, ok := ctx.Deadline()
			if query != tc.query || name != "chatgpt.com." || !ok || time.Until(deadline) > probeTimeout {
				t.Fatalf("unexpected query %s %s, deadline %v", query, name, deadline)
			}
			return ips, nil
		}, func(_ context.Context, network, addr string) (net.Conn, error) {
			dials++
			if network != tc.family || addr != netip.AddrPortFrom(tc.accept, 443).String() {
				t.Fatalf("unexpected dial %s %s", network, addr)
			}
			return nil, stop
		})
		for _, invalid := range []string{"chatgpt.com:80", "www.youtube.com:443", "127.0.0.1:443", "chatgpt.com.evil.invalid:443"} {
			if _, err := tr.DialContext(t.Context(), "tcp", invalid); err == nil || lookups != 0 {
				t.Fatalf("invalid destination %q reached lookup", invalid)
			}
		}
		if _, err := tr.DialContext(t.Context(), "tcp", "chatgpt.com:443"); describe(err).code != "dns" || dials != 0 {
			t.Fatalf("unsafe address accepted: dials %d, error %v", dials, err)
		}
		ips = append(ips, tc.accept)
		if _, err := tr.DialContext(t.Context(), "tcp", "chatgpt.com:443"); !errors.Is(err, stop) || dials != 1 {
			t.Fatalf("missing public dial: dials %d, error %v", dials, err)
		}
		tr.CloseIdleConnections()
	}
}

func TestAIDirectLatencyAndCancellation(t *testing.T) {
	fast := directResult{row: Result{OK: true, Ms: 101, TailMs: 120}, available: true}
	slow := directResult{row: Result{OK: true, Ms: 202, TailMs: 230}, available: true}
	if !fast.better(slow) || slow.better(fast) || fast.better(fast) {
		t.Fatal("wrong latency ordering or unstable tie")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, families := CheckAIDirect(ctx); got.Total != 0 || len(families) > 0 {
		t.Fatal("cancelled run retained results")
	}
}
