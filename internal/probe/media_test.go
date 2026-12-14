package probe

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/byShadow64/volna/internal/profiles"
)

func TestMediaAccessEvidenceWithoutRegionSymptom(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		target               endpoint
		status               int
		body, location, want string
	}{
		{"home", targets[0], 200, "<title>YouTube</title><a>Sign in</a>", "", ""},
		{"home challenge", targets[0], 200, "<title>Just a moment...</title>", "", "challenge"},
		{"region", targets[0], 200, "<p>Сервис недоступен в вашей стране</p>", "", "region"},
		{"player challenge", playerTarget, 200, "<p>Sign in to confirm you’re not a bot</p>", "", "challenge"},
		{"player login", playerTarget, 302, "", "https://accounts.google.com/ServiceLogin?continue=private", "login"},
		{"unrelated redirect", playerTarget, 302, "", "https://example.org/signin?continue=private", "http_302"},
		{"thumbnail challenge", targets[1], 200, "<p>Verify you are human</p>", "", "challenge"},
		{"thumbnail page", targets[1], 200, "<title>YouTube</title>", "", "content"},
		{"ordinary denial", targets[1], 403, "<title>403 Forbidden</title>", "", "http_403"},
		{"discord challenge", targets[2], 403, "<title>Just a moment</title>", "", "challenge"},
		{"discord image login", targets[3], 200, "<title>Sign in</title>", "", "login"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := probeClient(roundTrip(func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				resp := response(tc.status, "text/html", tc.body)
				if tc.location != "" {
					resp.Header.Set("Location", tc.location)
				}
				return resp, nil
			}))
			ctx := WithSymptoms(t.Context(), map[string]string{tc.target.service: "video"})
			row, _ := measure(ctx, client, tc.target, 1)
			if calls.Load() != 1 || row.OK != (tc.want == "") || row.Problem != tc.want || strings.Contains(row.Detail, "private") {
				t.Fatalf("want %q, got %+v after %d requests", tc.want, row, calls.Load())
			}
		})
	}
}

// Use fake time so that queuing for a slot takes much longer than the
// per-request timeout. Every endpoint still gets all five attempts.
func TestFullSelectionRequestBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, ids := QualityTargets(t.Context(), []string{
			"youtube", "discord", "ai", "telegram", "github", "gitlab", "npm", "pypi", "cursor", "copilot", "steam", "epic", "gog",
			"site:example.org", "site:example.com", "site:example.net", "site:example.ru",
		})
		if err := profiles.ValidateServices(ids); err != nil {
			t.Fatal(err)
		}
		expected := selectedTargets(ctx, ids)
		if len(expected) != len(AllHosts())+profiles.MaxCustomSites {
			t.Fatal(expected)
		}
		var active atomic.Int32
		start := time.Now()
		report := run(ctx, ids, 5, roundTrip(func(req *http.Request) (*http.Response, error) {
			if n := active.Add(1); n > 10 {
				t.Errorf("%d active requests", n)
			}
			defer active.Add(-1)
			time.Sleep(3 * time.Second)
			if err := req.Context().Err(); err != nil {
				return nil, err
			}
			switch req.URL.Host {
			case "i.ytimg.com":
				if req.URL.Path != "/vi/M7lc1UVf-VE/default.jpg" {
					t.Error(req.URL.Path)
				}
				return response(200, "image/jpeg", "\xff\xd8\xff"), nil
			case "www.youtube-nocookie.com":
				if req.URL.Path != "/embed/M7lc1UVf-VE" {
					t.Error(req.URL.Path)
				}
			case "cdn.discordapp.com":
				return response(200, "image/png", "\x89PNG\r\n\x1a\n"), nil
			case "gateway.discord.gg":
				resp := response(101, "", string(textFrame(greeting)))
				resp.Header.Set("Connection", "Upgrade")
				resp.Header.Set("Upgrade", "websocket")
				resp.Header.Set("Sec-WebSocket-Accept", handshakeAccept(req.Header.Get("Sec-WebSocket-Key")))
				return resp, nil
			case "registry.npmjs.org":
				return response(200, "application/json", "{}"), nil
			case "api.githubcopilot.com":
				return response(200, "text/plain", "OK"), nil
			}
			resp := response(200, "text/html", "<title>Home</title>")
			if req.Method == "HEAD" {
				resp.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{{}}}}
			}
			return resp, nil
		}))
		// With ten slots, the longest queue contains four hosts, each
		// measured five times. Serial execution would exceed the tune budget.
		if elapsed := time.Since(start); elapsed != time.Minute {
			t.Fatalf("full selection took %s of virtual time", elapsed)
		}
		if report.Total != len(expected) || report.Passed != report.Total {
			t.Fatalf("%+v", report)
		}
		for i, row := range report.Results {
			if row.Host != expected[i].host || row.Service != expected[i].service || row.Attempts != 5 || row.Successes != 5 || row.Ms != 3000 || row.TailMs != 3000 {
				t.Errorf("%+v", row)
			}
		}
	})
}
