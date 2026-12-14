package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/byShadow64/volna/internal/profiles"
)

func TestSurveyTargets(t *testing.T) {
	services := []string{"youtube", "discord", "chatgpt", "claude", "gemini", "studio", "perplexity", "telegram", "github", "gitlab", "npm", "pypi", "cursor", "copilot", "steam", "epic", "gog"}
	if err := profiles.ValidateServices(services); err != nil {
		t.Fatal(err)
	}
	base := selectedTargets(WithSymptoms(t.Context(), nil), services)
	if len(base) != 19 || !slices.Equal(selectedTargets(t.Context(), []string{"youtube", "discord", "ai"}), targets) {
		t.Fatal(base)
	}
	for _, id := range services {
		if !slices.ContainsFunc(base, func(e endpoint) bool { return e.service == id }) {
			t.Errorf("no baseline for %s", id)
		}
	}
	choices := map[string]string{}
	for _, id := range services {
		choices[id] = "app"
	}
	choices["discord"] = "voice"
	choices["youtube"] = "video"
	choices["github"] = "disconnect"
	choices["pypi"] = "latency"
	ctx := WithSymptoms(t.Context(), choices)
	clear(choices)
	all := selectedTargets(ctx, services)
	if len(all) != len(base)+len(applicationTargets)+1 || len(all) != len(AllHosts()) {
		t.Fatal(all)
	}
	for i, e := range all {
		if e.host != AllHosts()[i] || profiles.Owner(e.host) != e.service || !strings.HasPrefix(e.path, "/") {
			t.Fatal(e)
		}
	}
	if got := selectedTargets(ctx, []string{"discord"}); len(got) != 3 || kind(got[2]) != "gateway" || kind(got[1]) != "image" {
		t.Fatal(got)
	}
	if got := selectedTargets(ctx, []string{"youtube"}); len(got) != 3 || kind(got[2]) != "player" {
		t.Fatal(got)
	}
	if got := selectedTargets(ctx, []string{"claude"}); len(got) != 2 || kind(got[1]) != "tls" {
		t.Fatal(got)
	}
	custom := []string{"site:example.org", "site:example.org", "site:example.com", "site:example.net", "site:example.ru", "site:example.info", "site:localhost", "site:github.com"}
	if got := selectedTargets(ctx, custom); len(got) != 4 || got[0].host != "example.org" || got[3].path != "/" {
		t.Fatal(got)
	}
}

func TestSurveyResponseEvidence(t *testing.T) {
	for _, tc := range []struct {
		service, mime, body string
		status              int
		want                string
	}{
		{"copilot", "text/plain; charset=utf-8", "OK\n", 200, ""},
		{"copilot", "text/plain", "No", 200, "content"},
		{"npm", "application/json", "{}", 200, ""},
		{"npm", "text/html", "<html>Not a registry response</html>", 200, "content"},
		{"npm", "application/json; charset", "{}", 200, "content"},
		{"npm", "application/json", `{"error":"unavailable"}`, 200, "content"},
		{"npm", "application/json", "null", 200, "content"},
		{"site:example.org", "application/json", `{"status":"public"}`, 200, ""},
		{"site:example.org", "application/json", `{"error":"unsupported_region"}`, 200, "region"},
		{"site:example.org", "text/plain", "OK", 200, ""},
		{"site:example.org", "text/plain", "Доступ к сайту ограничен", 200, "blocked"},
		{"site:example.org", "", "Network authentication required", 200, "portal"},
		{"site:example.org", "text/plain", "Access denied", 403, "http_403"},
		{"site:example.org", "text/html", "<title>Just a moment</title>", 200, "challenge"},
		{"site:example.org", "text/html", "", 200, "empty"},
		{"site:example.org", "text/html", "<title>Login</title>", 200, "login"},
		{"telegram", "text/html", "<title>Unsupported country</title>", 403, "region"},
		{"claude", "text/html", "<title>Unsupported region</title>", 200, "region"},
	} {
		report := run(t.Context(), []string{tc.service}, 1, roundTrip(func(req *http.Request) (*http.Response, error) {
			if req.Method != "GET" || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.RawQuery != "" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
				t.Errorf("unexpected request %v", req)
			}
			return response(tc.status, tc.mime, tc.body), nil
		}))
		if report.Total != 1 || report.Results[0].Kind != "https" || report.Results[0].OK != (tc.want == "") || report.Results[0].Problem != tc.want {
			t.Errorf("%+v => %+v", tc, report)
		}
	}
	for _, verified := range []bool{false, true} {
		ctx := WithSymptoms(t.Context(), map[string]string{"claude": "app"})
		report := run(ctx, []string{"claude"}, 1, roundTrip(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "claude.ai" {
				return response(200, "text/html", "<title>Home</title>"), nil
			}
			if req.Method != "HEAD" || req.URL.Host != "api.anthropic.com" {
				t.Errorf("unexpected request %v", req)
			}
			resp := response(401, "", "")
			if verified {
				resp.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{{}}}}
			}
			return resp, nil
		}))
		if report.Total != 2 || report.Results[1].Kind != "tls" || report.Results[1].OK != verified || verified && report.Results[1].Detail != "TLS" {
			t.Fatal(report)
		}
	}
}

func TestSiteTransportGuard(t *testing.T) {
	ctx := t.Context()
	req := httptest.NewRequest("GET", "https://example.org/", nil)
	tr := customTransport(ctx, &http.Transport{})
	if p, err := tr.Proxy(req); err != nil || p != nil {
		t.Fatal(p, err)
	}
	for _, addr := range []string{"127.0.0.1:443", "[::1]:443", "example.org:555", "example.org", "github.com:443", "localhost:443"} {
		if c, err := tr.DialContext(ctx, "tcp", addr); c != nil || !errors.Is(err, errProxyConfig) {
			t.Error(addr, c, err)
		}
	}
	external := transportFor(http.ProxyURL(&url.URL{Scheme: "http", Host: "proxy.invalid:8080"}))
	if p, err := customTransport(ctx, external).Proxy(req); p != nil || !errors.Is(err, errProxyConfig) {
		t.Fatal(p, err)
	}
	local := netip.MustParseAddrPort("127.0.0.1:22334")
	route(external, local, []string{"google.com"})
	for host, bypass := range map[string]bool{"google.com": true, "gemini.google.com": false} {
		p, err := external.Proxy(httptest.NewRequest("GET", "https://"+host+"/", nil))
		if err != nil || p == nil || (p.Host == local.String()) == bypass {
			t.Fatal(host, p, err)
		}
	}
	if p, err := customTransport(context.WithValue(ctx, tunnelKey{}, local), external).Proxy(req); err != nil || p == nil || p.Host != local.String() {
		t.Fatal(p, err)
	}
}

func TestSurveyViaSelectedProfile(t *testing.T) {
	var count atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || !slices.Contains([]string{"example.org:443", "discord.com:443", "cdn.discordapp.com:443", "gateway.discord.gg:443"}, r.Host) {
			t.Errorf("unexpected connection %s %s", r.Method, r.Host)
		}
		count.Add(1)
		w.WriteHeader(502)
	}))
	defer proxy.Close()
	ctx := WithSymptoms(t.Context(), map[string]string{"discord": "voice"})
	report := Via(ctx, []string{"site:example.org", "discord"}, 1, proxy.Listener.Addr().String())
	if count.Load() != 4 || report.Total != 4 || report.Passed != 0 {
		t.Fatal(count.Load(), report)
	}
}

func TestCustomSiteProxyPolicyAndCancellation(t *testing.T) {
	req := httptest.NewRequest("GET", "https://example.org/", nil)
	direct := customTransport(t.Context(), transportFor(http.ProxyURL(nil)))
	defer direct.CloseIdleConnections()
	if p, err := direct.Proxy(req); err != nil || p != nil {
		t.Fatal(p, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if c, err := direct.DialContext(ctx, "tcp", "example.org:443"); c != nil || err == nil || errors.Is(err, errProxyConfig) {
		t.Fatal("cancelled direct route", c, err)
	}
}

func TestAutomaticYouTubePlayer(t *testing.T) {
	services := []string{"youtube", "discord", "ai", "telegram", "github", "gitlab", "npm", "pypi", "cursor", "copilot", "steam", "epic", "gog"}
	for _, test := range []struct {
		symptom string
		count   int
	}{{"auto", 20}, {"video", 20}, {"website", 19}, {"region", 19}} {
		ctx := WithSymptoms(t.Context(), map[string]string{"youtube": test.symptom})
		rows := selectedTargets(ctx, services)
		if Batches(services, map[string]string{"youtube": test.symptom}) != 2 || len(rows) != test.count || slices.Contains(rows, playerTarget) != (test.count == 20) {
			t.Fatalf("%s: %+v", test.symptom, rows)
		}
	}
}
