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
	"testing/synctest"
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
	row := got.Results[0]
	if row.Problem != "region" || row.IPv4.Problem != "region" || !strings.Contains(row.Detail, region.text) {
		t.Fatalf("the login prompt hid the restriction that prevented selecting the route: %+v", row)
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

func TestDirectTransportUsesAnotherPublicAddressAfterRefusal(t *testing.T) {
	first, second := netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("8.8.4.4")
	lookup := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{first, first, netip.MustParseAddr("10.0.0.1"),
			netip.MustParseAddr("2606:4700:4700::1111"), second}, nil
	}
	var calls []string
	tr := directTransport("tcp4", lookup, func(ctx context.Context, family, addr string) (net.Conn, error) {
		calls = append(calls, addr)
		switch addr {
		case "8.8.8.8:443":
			return nil, errors.New("connection refused")
		case "8.8.4.4:443":
			client, server := net.Pipe()
			server.Close()
			return client, nil
		default:
			t.Fatalf("unexpected address %s", addr)
			return nil, nil
		}
	})
	defer tr.CloseIdleConnections()
	conn, err := tr.DialContext(t.Context(), "tcp", "chatgpt.com:443")
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if len(calls) != 2 {
		t.Fatalf("expected one attempt per eligible address, got %v", calls)
	}
}

func TestDirectAddressFallbackKeepsDeadlineAndCancellation(t *testing.T) {
	for _, interrupt := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			tr := directTransport("tcp4", func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("8.8.4.4"),
					netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("1.0.0.1")}, nil
			}, func(ctx context.Context, _, _ string) (net.Conn, error) {
				calls++
				if interrupt {
					cancel()
				}
				<-ctx.Done()
				return nil, ctx.Err()
			})
			defer tr.CloseIdleConnections()
			start := time.Now()
			_, err := tr.DialContext(ctx, "tcp", "chatgpt.com:443")
			if interrupt {
				if !errors.Is(err, context.Canceled) || calls != 1 || time.Since(start) != 0 {
					t.Fatal("cancellation did not stop attempts", calls, err)
				}
			} else if !errors.Is(err, context.DeadlineExceeded) || calls != 3 || time.Since(start) != probeTimeout {
				t.Fatal("exceeded shared budget", calls, time.Since(start), err)
			}
		})
	}
}

func TestAIDirectKeepsRegionWhenAnotherAttemptTimesOut(t *testing.T) {
	calls := 0
	client := probeClient(roundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return response(403, "text/plain", "Service is not available in your country"), nil
		}
		return nil, context.DeadlineExceeded
	}))
	row, failures := measure(t.Context(), client, targets[4], 2)
	got := directOutcome(row, failures)
	if row.Problem != "region" || got.available || got.row.Problem != "region" || !strings.Contains(got.row.Detail, region.text) {
		t.Fatalf("regional refusal overwritten by timeout: %+v / %+v", row, got)
	}
}

func TestDirectTransportLookupError(t *testing.T) {
	failure := &net.DNSError{Err: "private resolution error", IsNotFound: true}
	tr := directTransport("tcp6", func(context.Context, string, string) ([]netip.Addr, error) {
		return nil, failure
	}, func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("dial after DNS failure")
		return nil, nil
	})
	defer tr.CloseIdleConnections()
	if _, err := tr.DialContext(t.Context(), "tcp", "chatgpt.com:443"); !errors.Is(err, failure) || describe(err).code != "dns" {
		t.Fatal(err)
	}
}

func TestDirectComparisonPrefersMoreRepliesBeforeLatency(t *testing.T) {
	one := directResult{row: Result{Problem: "http_403", Successes: 1, Attempts: 2, Ms: 600}}
	none := directResult{row: Result{Problem: "http_503", Attempts: 2, Ms: 20}}
	if !one.better(none) || none.better(one) {
		t.Fatal("fast failure masked a usable response")
	}
}

func TestLowercaseProxyExclusions(t *testing.T) {
	clearProxyEnv(t)
	t.Setenv("https_proxy", "http://proxy.invalid")
	t.Setenv("no_proxy", "claude.ai:443")
	if proxyRequired("claude.ai") || !proxyRequired("chatgpt.com") {
		t.Fatal("lowercase proxy exclusions ignored")
	}
}
