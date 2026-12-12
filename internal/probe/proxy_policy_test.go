package probe

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestProbeRejectsProxyCredentialsBeforeDial(t *testing.T) {
	for _, user := range []*url.Userinfo{url.User(""), url.User("test"), url.UserPassword("test", "synthetic")} {
		for _, mixed := range []bool{false, true} {
			p := &url.URL{Scheme: "http", Host: "proxy.invalid:8080", User: user}
			tr := transportFor(http.ProxyURL(p))
			if mixed {
				route(tr, netip.MustParseAddrPort("127.0.0.1:3128"), []string{"youtube.com", "ytimg.com"})
			}
			var calls atomic.Int32
			tr.DialContext = func(context.Context, string, string) (net.Conn, error) {
				calls.Add(1)
				return nil, errors.New("unexpected dial")
			}
			report := run(t.Context(), []string{"youtube"}, 1, tr)
			tr.CloseIdleConnections()
			if calls.Load() != 0 || report.Total != 2 || report.Passed != 0 {
				t.Fatal("proxy credentials were not rejected before connecting")
			}
			for _, r := range report.Results {
				if r.Problem != "proxyAuth" || r.Detail != errProxyAuth.Error() {
					t.Fatal("unexpected proxy authentication diagnostic")
				}
			}
		}
	}
}

func TestProbePreservesProxyExclusions(t *testing.T) {
	proxy := &url.URL{Scheme: "https", Host: "proxy.invalid"}
	tr := transportFor(func(req *http.Request) (*url.URL, error) {
		switch req.URL.Host {
		case "excluded.test":
			return nil, nil
		case "proxied.test":
			return proxy, nil
		default:
			return nil, errors.New("private configuration details")
		}
	})
	defer tr.CloseIdleConnections()
	for _, host := range []string{"excluded.test", "proxied.test", "invalid.test"} {
		req, _ := http.NewRequest(http.MethodGet, "https://"+host, nil)
		got, err := tr.Proxy(req)
		switch host {
		case "excluded.test":
			if got != nil || err != nil {
				t.Fatal("explicit exclusion ignored")
			}
		case "proxied.test":
			if got != proxy || err != nil {
				t.Fatal("ordinary proxy changed")
			}
		case "invalid.test":
			if got != nil || err != errProxyConfig || describe(err).code != "proxyConfig" {
				t.Fatal("proxy configuration error was not sanitized")
			}
		}
	}
}
