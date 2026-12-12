// Package probe checks a fixed set of public pages and static assets.
// Success is evidence of HTTPS access only, not video or voice quality.
package probe

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

type Report struct {
	Passed   int      `json:"passed"`
	Total    int      `json:"total"`
	MedianMs int      `json:"medianMs"` // Median of working hosts' median times.
	Results  []Result `json:"results"`
}

type Result struct {
	// Present only in the separate AI window. No IP addresses or page text.
	IPv4      *FamilyCheck `json:"ipv4,omitempty"`
	IPv6      *FamilyCheck `json:"ipv6,omitempty"`
	Service   string       `json:"service"`
	Host      string       `json:"host"`
	OK        bool         `json:"ok"`
	Ms        int          `json:"ms"`
	Detail    string       `json:"detail"`
	Problem   string       `json:"problem,omitempty"` // Failure category on unsuccessful rows.
	Attempts  int          `json:"attempts"`
	Successes int          `json:"successes"`
	TailMs    int          `json:"tailMs"` // Slowest successful response. Zero if none succeeded.
}

type endpoint struct {
	service, host, path, mediaType string
}

const (
	prefixLimit  = 512
	probeTimeout = 4 * time.Second
)

var targets = []endpoint{
	{"youtube", "www.youtube.com", "/", "text/html"},
	{"youtube", "i.ytimg.com", "/vi/M7lc1UVf-VE/default.jpg", "image/jpeg"},
	{"discord", "discord.com", "/", "text/html"},
	{"discord", "cdn.discordapp.com", "/embed/avatars/0.png", "image/png"},
	{"ai", "chatgpt.com", "/", "text/html"},
	{"ai", "claude.ai", "/", "text/html"},
	{"ai", "gemini.google.com", "/", "text/html"},
	// The root redirects signed-out visitors here. Probe this fixed public
	// page directly without accepting arbitrary Location URLs.
	{"ai", "aistudio.google.com", "/welcome", "text/html"},
	{"ai", "www.perplexity.ai", "/", "text/html"},
}

// Hosts returns a copy in report order for the environment proxy check.
func Hosts() []string {
	hosts := make([]string, len(targets))
	for i, target := range targets {
		hosts[i] = target.host
	}
	return hosts
}

// Run checks each selected host concurrently, with 1–5 attempts per host.
// Unknown service names are ignored. A cancelled run returns an empty report.
func Run(ctx context.Context, services []string, rounds int) Report {
	transport := newTransport()
	defer transport.CloseIdleConnections()
	return run(ctx, services, rounds, transport)
}

// Via checks the same targets through Volna's loopback CONNECT proxy. An
// invalid proxy address must never silently turn this into a direct test.
func Via(ctx context.Context, services []string, rounds int, addr string) Report {
	return ViaExcept(ctx, services, rounds, addr, nil)
}

// ViaExcept tests a mixed profile. Names in directHosts and their subdomains
// follow the same route as Run, including any environment proxy settings.
func ViaExcept(ctx context.Context, services []string, rounds int, addr string, directHosts []string) Report {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || ap.Addr() != netip.MustParseAddr("127.0.0.1") || ap.Port() == 0 {
		return Report{Results: []Result{}}
	}
	transport := newTransport()
	route(transport, ap, directHosts)
	defer transport.CloseIdleConnections()
	return run(ctx, services, rounds, transport)
}

func route(t *http.Transport, addr netip.AddrPort, directHosts []string) {
	normal := t.Proxy
	local := &url.URL{Scheme: "http", Host: addr.String()}
	t.OnProxyConnectResponse = tunnelCheck(local)
	t.Proxy = func(req *http.Request) (*url.URL, error) {
		host := strings.ToLower(strings.TrimSuffix(req.URL.Hostname(), "."))
		for _, suffix := range directHosts {
			domain := strings.ToLower(strings.TrimSuffix(suffix, "."))
			if domain != "" && (host == domain || strings.HasSuffix(host, "."+domain)) {
				return normal(req)
			}
		}
		return local, nil
	}
}

func newTransport() *http.Transport {
	return transportFor(http.ProxyFromEnvironment)
}

func transportFor(selectProxy func(*http.Request) (*url.URL, error)) *http.Transport {
	return &http.Transport{
		Proxy: func(req *http.Request) (*url.URL, error) {
			// Honor NO_PROXY first. A selected proxy with userinfo would
			// otherwise make net/http send Proxy-Authorization automatically.
			p, err := selectProxy(req)
			if err != nil {
				return nil, errProxyConfig
			}
			if p != nil && p.User != nil {
				return nil, errProxyAuth
			}
			return p, nil
		},
		OnProxyConnectResponse: tunnelCheck(nil),
		MaxResponseHeaderBytes: 64 << 10,
		DisableKeepAlives:      true, // Exercise a new connection for every measurement.
		ForceAttemptHTTP2:      true,
	}
}

func probeClient(transport http.RoundTripper) *http.Client {
	return &http.Client{
		Transport: transport,
		Timeout:   probeTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func run(ctx context.Context, services []string, rounds int, transport http.RoundTripper) Report {
	client := probeClient(transport)
	var selected []endpoint
	for _, target := range targets {
		if slices.Contains(services, target.service) {
			selected = append(selected, target)
		}
	}
	rows := make([]Result, len(selected))
	var wg sync.WaitGroup
	for i, target := range selected {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows[i], _ = measure(ctx, client, target, min(5, max(1, rounds)))
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return Report{Results: []Result{}}
	}
	return summarize(rows)
}

func summarize(rows []Result) Report {
	var good []int
	for _, row := range rows {
		if row.OK {
			good = append(good, row.Ms)
		}
	}
	return Report{Passed: len(good), Total: len(rows), MedianMs: median(good), Results: rows}
}

func measure(ctx context.Context, client *http.Client, target endpoint, rounds int) (Result, []issue) {
	var times, failed []int
	var problems []issue
	var last issue
	for i := 0; i < rounds && ctx.Err() == nil; i++ {
		start := time.Now()
		problem := check(ctx, client, target)
		ms := max(1, int(time.Since(start).Milliseconds()))
		if problem.code == "" {
			times = append(times, ms)
		} else {
			failed = append(failed, ms)
			problems = append(problems, problem)
			last = problem
		}
	}
	ok := len(times) > rounds/2
	ms := median(times)
	code := ""
	if !ok {
		ms = median(failed)
		code = last.code
	}
	detail := resultDetail(len(times), rounds, last)
	tail := 0
	if len(times) > 0 {
		tail = slices.Max(times)
	}
	return Result{Service: target.service, Host: target.host, OK: ok, Ms: ms, Detail: detail, Problem: code,
		Attempts: len(times) + len(failed), Successes: len(times), TailMs: tail}, problems
}

func resultDetail(successes, rounds int, problem issue) string {
	detail := problem.text
	if detail == "" {
		detail = "HTTP 200"
	}
	if rounds > 1 {
		detail = fmt.Sprintf("Успешно %d из %d · %s", successes, rounds, detail)
	}
	return detail
}

func check(ctx context.Context, client *http.Client, target endpoint) issue {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+target.host+target.path, nil)
	if err != nil {
		return issue{"invalid", "Ошибка адреса"}
	}
	resp, err := client.Do(req)
	if err != nil {
		return describe(err)
	}
	defer resp.Body.Close()
	kind, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if target.service == "ai" {
		if denied := aiInterruption(req.URL, resp, kind); denied.code != "" {
			return denied
		}
	}
	if resp.StatusCode != http.StatusOK {
		return issue{fmt.Sprintf("http_%d", resp.StatusCode), fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	if err != nil || kind != target.mediaType {
		return issue{"content", "Неожиданный тип ответа"}
	}
	// A headers-only response can succeed even on a broken connection.
	prefix, err := io.ReadAll(io.LimitReader(resp.Body, prefixLimit))
	if err != nil {
		return describe(err)
	}
	if len(prefix) == 0 {
		return issue{"empty", "Пустой ответ"}
	}
	if kind == "text/html" {
		return checkPage(prefix, target.service == "ai")
	}
	if http.DetectContentType(prefix) != kind {
		return issue{"content", "Неожиданный формат изображения"}
	}
	return issue{}
}

func median(values []int) int {
	if len(values) == 0 {
		return 0
	}
	slices.Sort(values)
	return (values[(len(values)-1)/2] + values[len(values)/2]) / 2
}

// Better accepts comparable, nonempty reports only. Preserve every working host,
// including a guard against large slowdowns, before comparing coverage and speed.
func Better(candidate, baseline Report) bool {
	if candidate.Total == 0 || candidate.Total != baseline.Total ||
		len(candidate.Results) != candidate.Total || len(baseline.Results) != baseline.Total {
		return false
	}
	stable := true
	for i, old := range baseline.Results {
		cur := candidate.Results[i] // Run always emits the same order, independent of timing.
		if cur.Service != old.Service || cur.Host != old.Host {
			return false
		}
		// A faster median cannot offset a less reliable connection.
		if old.Attempts > 0 && (cur.Attempts < old.Attempts || cur.Successes*old.Attempts < old.Successes*cur.Attempts) {
			return false
		}
		if cur.OK && cur.Successes < cur.Attempts {
			stable = false
		}
		if old.OK && (!cur.OK || cur.Ms-old.Ms > max(100, old.Ms/4) ||
			old.TailMs > 0 && cur.TailMs-old.TailMs > max(100, old.TailMs/4)) {
			return false
		}
	}
	if candidate.Passed != baseline.Passed {
		return candidate.Passed > baseline.Passed
	}
	gain := baseline.MedianMs - candidate.MedianMs
	return stable && candidate.Passed > 0 && gain >= 50 && gain*5 >= baseline.MedianMs
}
