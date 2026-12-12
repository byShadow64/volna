package probe

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestViaUsesOnlyExplicitProxy(t *testing.T) {
	var home, cdn atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Header.Get("Proxy-Authorization") != "" {
			t.Errorf("unexpected proxy request: %s %s", r.Method, r.Host)
		}
		switch r.Host {
		case "discord.com:443":
			home.Add(1)
		case "cdn.discordapp.com:443":
			cdn.Add(1)
		default:
			t.Errorf("unexpected CONNECT target %q", r.Host)
		}
		// Reject every CONNECT before any real service can be reached.
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()

	report := Via(t.Context(), []string{"discord"}, 2, proxy.Listener.Addr().String())
	if report.Total != 2 || report.Passed != 0 || home.Load() != 2 || cdn.Load() != 2 {
		t.Fatalf("report %+v, requests %d, %d", report, home.Load(), cdn.Load())
	}
}

func TestMixedProfileRoutesByDomainBoundary(t *testing.T) {
	local := netip.MustParseAddrPort("127.0.0.1:41234")
	env := &url.URL{Scheme: "http", Host: "proxy.invalid:8080"}
	tr := newTransport()
	tr.Proxy = http.ProxyURL(env)
	route(tr, local, []string{"YouTube.com", "ytimg.com."})
	for host, normal := range map[string]bool{
		"youtube.com": true, "www.youtube.com": true, "A.B.YOUTUBE.com.": true,
		"i.ytimg.com:443": true, "notyoutube.com": false, "youtube.com.invalid": false,
		"discord.com": false, "cdn.discordapp.com": false,
	} {
		req := httptest.NewRequest("GET", "https://"+host+"/", nil)
		got, err := tr.Proxy(req)
		if err != nil || got == nil || (normal && got != env) || (!normal && got.Host != local.String()) {
			t.Errorf("%s: wrong route %v (%v)", host, got, err)
		}
	}
}

func TestViaRejectsInvalidAddresses(t *testing.T) {
	for _, addr := range []string{"", "localhost:3128", "192.0.2.1:8080", "127.0.0.1:0", "127.0.0.1:65536", "127.0.0.1:1234@host"} {
		if r := Via(t.Context(), []string{"discord"}, 1, addr); r.Total != 0 || len(r.Results) != 0 {
			t.Errorf("accepted invalid proxy %q", addr)
		}
	}
}
