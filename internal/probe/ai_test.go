package probe

import (
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAIAndDiscordTargets(t *testing.T) {
	want := []string{"www.youtube.com", "i.ytimg.com", "discord.com", "cdn.discordapp.com", "chatgpt.com", "claude.ai"}
	hosts := Hosts()
	if !slices.Equal(hosts, want) {
		t.Fatal(hosts)
	}
	hosts[4] = "other.invalid"
	if !slices.Equal(Hosts(), want) {
		t.Fatal("Hosts exposed the probe configuration")
	}

	var calls atomic.Int32
	transport := roundTrip(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		if req.Method != "GET" || req.URL.Scheme != "https" || req.URL.RawQuery != "" ||
			req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Errorf("unexpected request %v", req)
		}
		switch req.URL.Host {
		case "cdn.discordapp.com":
			return response(200, "image/png", "\x89PNG\r\n\x1a\n"), nil
		case "discord.com", "chatgpt.com", "claude.ai":
			if req.URL.Path != "/" {
				t.Error(req.URL.Path)
			}
			resp := response(200, "text/html", "<html><title>Home</title><a>Log in</a></html>")
			resp.Header.Set("Set-Cookie", "session=private")
			return resp, nil
		default:
			t.Errorf("unexpected host %s", req.URL.Host)
			return response(403, "", ""), nil
		}
	})
	report := run(t.Context(), []string{"ai", "discord", "ai"}, 2, transport)
	if report.Total != 4 || report.Passed != 4 || calls.Load() != 8 {
		t.Fatal(report)
	}
	for i, row := range report.Results {
		if row.Host != want[i+2] || row.Service != targets[i+2].service || row.Successes != 2 {
			t.Fatal(row)
		}
	}
}

func TestAIInterruptionDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		status               int
		page, location, code string
	}{
		{"public", 200, "<html><title>Claude</title><button>Sign in</button></html>", "", ""},
		{"script", 200, "<html><script>prompt='Log in to continue'</script><style>Verify you are human</style>", "", ""},
		{"relative", 302, "", "/login?token=private", "login"},
		{"absolute", 307, "", "https://claude.ai/login/", "login"},
		{"unrelated", 302, "", "https://other.invalid/login?token=private", "http_302"},
		{"credentials", 302, "", "https://private@claude.ai/login", "http_302"},
		{"plaintext", 302, "", "http://claude.ai/login", "http_302"},
		{"other", 308, "", "/start", "http_308"},
		{"unauthorized", 401, "private", "", "login"},
		{"forbidden", 403, "private", "", "http_403"},
		{"quota", 429, "private", "", "http_429"},
		{"restricted", 451, "private", "", "http_451"},
		{"title", 200, "<title>Log In | Claude</title>", "", "login"},
		{"prompt", 200, "<p>Войдите, чтобы продолжить</p>", "", "login"},
		{"challenge", 200, "<title>Just a moment...</title>", "", "challenge"},
		{"challengeText", 200, "<p>Verify you are <b>human</b></p>", "", "challenge"},
		{"challengeHeader", 403, "private", "", "challenge"},
		{"regional", 200, "<p>Claude is not available in your country</p>", "", "blocked"},
		{"portal", 200, "<title>Sign in to the network</title>", "", "portal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			transport := roundTrip(func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				if req.URL.Host == "chatgpt.com" {
					resp := response(303, "text/html", "")
					resp.Header.Set("Location", "https://auth.openai.com/log-in?state=private")
					return resp, nil
				}
				resp := response(tc.status, "text/html", tc.page)
				if tc.location != "" {
					resp.Header.Set("Location", tc.location)
				}
				if tc.name == "challengeHeader" {
					resp.Header.Set("Cf-Mitigated", "challenge")
				}
				return resp, nil
			})
			report := run(t.Context(), []string{"ai"}, 1, transport)
			if calls.Load() != 2 || report.Total != 2 || report.Results[0].Problem != "login" ||
				report.Results[1].Problem != tc.code || report.Results[1].OK != (tc.code == "") {
				t.Fatal(report)
			}
			for _, row := range report.Results {
				if row.Service != "ai" || row.Detail == "" || strings.Contains(row.Detail, "private") {
					t.Fatal(row)
				}
			}
		})
	}
}
