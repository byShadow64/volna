package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAIAndDiscordTargets(t *testing.T) {
	want := []string{"www.youtube.com", "i.ytimg.com", "discord.com", "cdn.discordapp.com",
		"chatgpt.com", "claude.ai", "gemini.google.com", "aistudio.google.com", "www.perplexity.ai"}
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
		case "discord.com", "chatgpt.com", "claude.ai", "gemini.google.com", "aistudio.google.com", "www.perplexity.ai":
			path := "/"
			if req.URL.Host == "aistudio.google.com" {
				path = "/welcome"
			}
			if req.URL.Path != path {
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
	if report.Total != 7 || report.Passed != 7 || calls.Load() != 14 {
		t.Fatal(report)
	}
	for i, row := range report.Results {
		service := "ai"
		if i < 2 {
			service = "discord"
		}
		if row.Host != want[i+2] || row.Service != service || row.Successes != 2 {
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
		{"regional", 200, "<p>Claude is not available in your country</p>", "", "region"},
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
			if calls.Load() != 5 || report.Total != 5 || report.Results[0].Problem != "login" ||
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

func TestAISeparatesOriginAndConnectionFailures(t *testing.T) {
	var calls atomic.Int32
	transport := roundTrip(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		switch req.URL.Host {
		case "chatgpt.com":
			return response(403, "application/json", `{"error":{"code":"unsupported_country_region_territory","message":"private"}}`), nil
		case "claude.ai":
			return nil, &tls.CertificateVerificationError{Err: errors.New("private")}
		case "gemini.google.com":
			resp := response(302, "", "")
			resp.Header.Set("Location", "https://accounts.google.com/ServiceLogin?continue=private")
			return resp, nil
		case "aistudio.google.com":
			return response(403, "text/html", "<title>403 Forbidden</title>private"), nil
		case "www.perplexity.ai":
			return response(403, "text/html", "<title>Just a moment...</title>private"), nil
		default:
			t.Errorf("unexpected follow-up request to %s", req.URL.Host)
			return response(200, "text/html", "<title>Home</title>"), nil
		}
	})
	got := run(t.Context(), []string{"ai"}, 3, transport)
	if got.Passed != 0 || got.Total != 5 || got.MedianMs != 0 || calls.Load() != 15 {
		t.Fatal(got)
	}
	for i, code := range []string{"region", "tls", "login", "http_403", "challenge"} {
		r := got.Results[i]
		if r.Problem != code || r.Service != "ai" || r.Host != Hosts()[4+i] || r.OK ||
			r.Successes != 0 || r.Attempts != 3 || strings.Contains(r.Detail, "private") {
			t.Fatalf("want %s, got %+v", code, r)
		}
	}
}

func TestAIRedirectAllowlist(t *testing.T) {
	for _, tc := range []struct {
		location, google, other string
	}{
		{"https://accounts.google.com/ServiceLogin?continue=private", "login", "http_302"},
		{"https://accounts.google.com:443/v3/signin/identifier?flow=private", "login", "http_302"},
		{"//ACCOUNTS.GOOGLE.COM/signin/v2/identifier", "login", "http_302"},
		{"https://www.google.com/sorry/index?continue=private", "challenge", "http_302"},
		{"https://accounts.google.com:8443/ServiceLogin", "http_302", "http_302"},
		{"https://accounts.google.com.other.invalid/ServiceLogin", "http_302", "http_302"},
		{"https://private@accounts.google.com/ServiceLogin", "http_302", "http_302"},
		{"http://accounts.google.com/ServiceLogin", "http_302", "http_302"},
		{"https://accounts.google.com/other?next=/ServiceLogin", "http_302", "http_302"},
		{"/sign-in?next=private", "login", "login"},
		{"/auth/unsupported-country?state=private", "region", "region"},
		{"/auth/error?error=unsupported_country&state=private", "region", "region"},
		{"https://other.invalid/auth/error?error=unsupported_country", "http_302", "http_302"},
	} {
		var calls atomic.Int32
		got := run(t.Context(), []string{"ai"}, 1, roundTrip(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			resp := response(302, "text/html", "")
			resp.Header.Set("Location", tc.location)
			return resp, nil
		}))
		if calls.Load() != 5 || got.Total != 5 || got.Passed != 0 {
			t.Fatalf("redirect followed or accepted: %+v", got)
		}
		for _, row := range got.Results {
			want := tc.other
			if row.Host == "gemini.google.com" || row.Host == "aistudio.google.com" {
				want = tc.google
			}
			if row.Problem != want || strings.Contains(row.Detail, "private") {
				t.Errorf("%s: want %s, got %+v", tc.location, want, row)
			}
		}
	}
}

func TestAIRegionalAndAccountNotices(t *testing.T) {
	for _, tc := range []struct {
		status           int
		kind, body, code string
	}{
		{200, "text/html", "<title>Gemini</title>Gemini isn’t currently available in your country.", "region"},
		{403, "text/html", "<title>Access denied</title><p>AI Studio is not supported in your region.</p>", "region"},
		{403, "text/html", "<title>Unsupported country</title>private", "region"},
		{403, "text/plain", "unsupported_country_region_territory", "region"},
		{403, "text/plain", "Unsupported country code for phone number", "http_403"},
		{451, "text/plain", "Сервис недоступен в вашем регионе.", "region"},
		{403, "application/json; charset=utf-8", `{"error":{"code":"unsupported_country_region_territory"}}`, "region"},
		{400, "application/json", `{"error":{"code":400,"message":"User location is not supported for the API use."}}`, "region"},
		{200, "application/json", `{"error":"unsupported_region"}`, "region"},
		{403, "application/json", `{"error":{"message":"Access denied"},"debug":"unsupported_country"}`, "http_403"},
		{403, "application/json", `{"error":{"code":"unsupported_country"`, "http_403"},
		{403, "text/html", "<script>const text='not available in your country'</script>", "http_403"},
		{451, "text/plain", "Unavailable for legal reasons", "http_451"},
		{200, "text/html", "<p>Perplexity</p><button>Sign in</button>", ""},
		{200, "text/html", "<title>Sign in to Perplexity</title>", "login"},
		{200, "text/html", "<title>Sign in - Google Accounts</title>", "login"},
		{200, "text/html", "<title>Gemini</title><script>location='unsupported_country'</script>", ""},
		{503, "text/html", "<title>Just a moment...</title>", "challenge"},
		{403, "text/html", "<p>Complete the CAPTCHA to continue.</p>", "challenge"},
	} {
		client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return response(tc.status, tc.kind, tc.body), nil
		})}
		got := check(t.Context(), client, targets[6])
		if got.code != tc.code || (tc.code == "region" && got.text != "Сервис недоступен в вашем регионе") {
			t.Errorf("status %d and %q: want %s, got %v", tc.status, tc.body, tc.code, got)
		}
	}
}

func TestAIDenialReadIsBounded(t *testing.T) {
	body := strings.NewReader(strings.Repeat("x", 2048) + " not available in your region")
	size := body.Len()
	client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		resp := response(403, "text/html", "")
		resp.Body = io.NopCloser(body)
		return resp, nil
	})}
	if got := check(t.Context(), client, targets[6]); got.code != "http_403" || size-body.Len() != 512 {
		t.Fatalf("read %d bytes, issue %v", size-body.Len(), got)
	}
}

func TestPartialSuccessDistinguishesServicePolicyFromConnectionLoss(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		text   string
		policy bool
	}{
		"login":     {401, "", true},
		"challenge": {403, "<title>Just a moment</title>", true},
		"region":    {403, "<title>Unsupported country</title>", true},
		"timeout":   {0, "", false},
		"complete":  {200, "<title>Home</title>", false},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			client := probeClient(roundTrip(func(*http.Request) (*http.Response, error) {
				calls++
				if calls != 1 {
					return response(200, "text/html", "<title>Home</title>"), nil
				}
				if tc.status == 0 {
					return nil, context.DeadlineExceeded
				}
				return response(tc.status, "text/html", tc.text), nil
			}))
			got, _ := measure(t.Context(), client, targets[4], 3)
			if !got.OK || got.Problem != "" || got.Attempts != 3 || got.PolicyInterrupted != tc.policy {
				t.Fatalf("wrong repair signal: %+v", got)
			}
		})
	}
}
