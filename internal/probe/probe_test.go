package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func response(status int, contentType, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {contentType}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestRunLimitsRoundsAndAggregatesByHost(t *testing.T) {
	var home, cdn atomic.Int32
	transport := roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.Scheme != "https" || req.Header.Get("Cookie") != "" {
			t.Errorf("unexpected request %v", req)
		}
		switch req.URL.Host {
		case "discord.com":
			if home.Add(1) == 1 {
				return nil, context.DeadlineExceeded
			}
			resp := response(200, "text/html; charset=utf-8", "<html>ok</html>")
			resp.Header.Set("Set-Cookie", "foo=bar")
			return resp, nil
		case "cdn.discordapp.com":
			if cdn.Add(1) == 1 {
				return response(200, "image/png", "\x89PNG\r\n\x1a\n"), nil
			}
			resp := response(302, "text/html", "")
			resp.Header.Set("Location", "https://other.invalid/")
			return resp, nil
		default:
			t.Errorf("unexpected URL %s", req.URL)
			return nil, errors.New("unexpected request")
		}
	})
	report := run(t.Context(), []string{"unknown", "discord", "discord"}, 10, transport)
	if report.Total != 2 || report.Passed != 1 || home.Load() != 5 || cdn.Load() != 5 {
		t.Fatalf("%+v, requests %d and %d", report, home.Load(), cdn.Load())
	}
	first, second := report.Results[0], report.Results[1]
	if first.Host != "discord.com" || !first.OK || report.MedianMs != first.Ms ||
		!strings.Contains(first.Detail, "4 из 5") || second.OK || !strings.Contains(second.Detail, "HTTP 302") {
		t.Fatalf("%+v", report)
	}
	if first.Problem != "" || second.Problem != "http_302" || first.Attempts != 5 || first.Successes != 4 || first.TailMs < first.Ms ||
		second.Attempts != 5 || second.Successes != 1 || second.TailMs < 1 {
		t.Fatalf("%+v", report)
	}
}

func TestRunRejectsEmptyOrInvalidContent(t *testing.T) {
	report := run(t.Context(), []string{"youtube"}, 0, roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "www.youtube.com" {
			return response(200, "text/html", ""), nil
		}
		return response(200, "image/jpeg", "<html>bad</html>"), nil
	}))
	if report.Total != 2 || report.Passed != 0 || report.MedianMs != 0 ||
		report.Results[0].Detail != "Пустой ответ" || report.Results[1].Detail != "Неожиданный формат изображения" ||
		report.Results[0].TailMs != 0 || report.Results[0].Attempts != 1 || report.Results[0].Successes != 0 {
		t.Fatalf("%+v", report)
	}
}

func TestRunBoundsRead(t *testing.T) {
	const start = "<!doctype html><html><head><script>"
	body := strings.NewReader(start + strings.Repeat("x", 2048-len(start)))
	client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		resp := response(200, "text/html", "")
		resp.Body = io.NopCloser(body)
		return resp, nil
	})}
	if problem := check(t.Context(), client, targets[0]); problem.code != "" || body.Len() != 2048-512 {
		t.Fatalf("remaining %d, problem %q", body.Len(), problem)
	}
}

func TestCancelDiscardsPartialResults(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	report := run(ctx, []string{"youtube"}, 3, roundTrip(func(*http.Request) (*http.Response, error) {
		cancel()
		return response(200, "text/html", "<html></html>"), nil
	}))
	if report.Total != 0 || len(report.Results) != 0 {
		t.Fatal(report)
	}
}

func TestErrorsDoNotDiscloseNetworkDetails(t *testing.T) {
	for err, want := range map[error]string{
		&net.DNSError{Name: "sensitive.invalid"}:                     "Ошибка DNS",
		&tls.CertificateVerificationError{Err: errors.New("secret")}: "Ошибка сертификата TLS",
		context.DeadlineExceeded:                                     "Время ожидания истекло",
		errors.New("secret"):                                         "Ошибка соединения",
	} {
		if got := describe(err).text; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// A zero latency represents a failed request in these fixtures.
func fixture(times ...int) Report {
	var good []int
	var rows []Result
	for i, ms := range times {
		if ms > 0 {
			good = append(good, ms)
		}
		rows = append(rows, Result{Service: targets[i].service, Host: targets[i].host, OK: ms > 0, Ms: ms})
	}
	return Report{Passed: len(good), Total: len(rows), MedianMs: median(good), Results: rows}
}

func TestBetter(t *testing.T) {
	original := fixture(300, 100, 400, 0)
	if original.MedianMs != 300 || fixture(100, 300).MedianMs != 200 {
		t.Fatal("incorrect median")
	}
	for name, tc := range map[string]struct {
		candidate Report
		want      bool
	}{
		"coverage":                    {fixture(340, 90, 401, 900), true},
		"latency":                     {fixture(240, 100, 400, 0), true},
		"small improvement":           {fixture(245, 100, 400, 0), false},
		"lost endpoint":               {fixture(0, 100, 100, 100), false},
		"regression despite coverage": {fixture(100, 100, 501, 100), false},
		"different selection":         {fixture(100, 100), false},
		"cancelled":                   {fixture(), false},
		"unchanged":                   {original, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Better(tc.candidate, original); got != tc.want {
				t.Fatalf("Better() = %v, want %v", got, tc.want)
			}
		})
	}
	if Better(fixture(100), fixture(149)) || Better(fixture(0), fixture(0)) {
		t.Fatal("insignificant gain or all-failed comparison accepted")
	}
}

func TestManualComparisonRequiresStableResponses(t *testing.T) {
	base := fixture(400, 200)
	base.Results[0].Successes, base.Results[0].Attempts, base.Results[0].TailMs = 3, 3, 500
	for _, tc := range []struct {
		successes, attempts, tail int
		want                      bool
	}{
		{3, 3, 400, true},
		{2, 3, 400, false},
		{4, 5, 400, false},
		{3, 3, 625, true},
		{3, 3, 626, false},
	} {
		candidate := fixture(100, 200)
		row := &candidate.Results[0]
		row.Successes, row.Attempts, row.TailMs = tc.successes, tc.attempts, tc.tail
		if got := Better(candidate, base); got != tc.want {
			t.Errorf("candidate %+v: got %v, want %v", row, got, tc.want)
		}
	}
}

func TestManualComparisonRejectsUnconfirmedSpeedup(t *testing.T) {
	measured := func(ms, successes, attempts int) Report {
		r := fixture(ms)
		r.Results[0].Attempts = attempts
		r.Results[0].Successes = successes
		r.Results[0].TailMs = ms + 20
		return r
	}
	if Better(measured(100, 2, 3), measured(400, 2, 3)) {
		t.Fatal("equal losses were presented as a speed-only improvement")
	}
	if Better(measured(100, 1, 1), measured(400, 3, 3)) {
		t.Fatal("shortened measurement was presented as a speed improvement")
	}
	if !Better(measured(100, 3, 3), measured(400, 2, 3)) {
		t.Fatal("stable recovery was rejected")
	}
}

func TestRunCancelledBeforeDispatch(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got := Run(ctx, []string{"youtube", "discord", "ai", "site:example.org"}, 5)
	if got.Total != 0 || got.Results == nil || len(got.Results) != 0 {
		t.Fatal(got)
	}
}

func TestRefuseMalformedTargets(t *testing.T) {
	for _, target := range []endpoint{targets[0], applicationTargets[0]} {
		target.path = "/private\n"
		got := check(t.Context(), nil, target)
		if got.code != "invalid" || strings.Contains(got.text, "private") {
			t.Fatalf("malformed URL %q returned %+v", target.path, got)
		}
	}
}

func TestTruncatedBody(t *testing.T) {
	for status, want := range map[int]string{200: "network", 403: "http_403"} {
		client := probeClient(roundTrip(func(*http.Request) (*http.Response, error) {
			resp := response(status, "text/html", "")
			r, w := io.Pipe()
			w.CloseWithError(errors.New("private body error"))
			resp.Body = r
			return resp, nil
		}))
		if got := check(t.Context(), client, targets[4]); got.code != want || strings.Contains(got.text, "private") {
			t.Fatalf("HTTP %d: %+v", status, got)
		}
	}
}

func TestBetterRejectsIncomparableChecks(t *testing.T) {
	base := fixture(300)
	faster := fixture(70)
	for _, change := range []func(*Result){
		func(r *Result) { r.Service = "discord" },
		func(r *Result) { r.Host = "i.ytimg.com" },
		func(r *Result) { r.Kind = "tls" },
	} {
		candidate := fixture(70)
		change(&candidate.Results[0])
		if !Better(faster, base) || Better(candidate, base) {
			t.Fatal("compared different checks", candidate.Results[0])
		}
	}
}
