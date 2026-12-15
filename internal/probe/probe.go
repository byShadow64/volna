// Package probe checks public service pages, assets and validated custom sites.
// Success is evidence of HTTPS access only, not video or voice quality.
package probe

import (
	"bytes"
	"context"
	"encoding/json"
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

	"github.com/byShadow64/volna/internal/profiles"
)

type Report struct {
	Passed   int      `json:"passed"`
	Total    int      `json:"total"`
	MedianMs int      `json:"medianMs"` // Median of working hosts' median times.
	Results  []Result `json:"results"`
}

type Result struct {
	// Successful rows have no Problem code. Let auto-repair distinguish
	// explicit refusals and certificate errors from lost replies.
	PolicyInterrupted bool `json:"-"`
	// Present only in the separate AI window. No IP addresses or page text.
	IPv4      *FamilyCheck `json:"ipv4,omitempty"`
	IPv6      *FamilyCheck `json:"ipv6,omitempty"`
	Service   string       `json:"service"`
	Kind      string       `json:"kind,omitempty"`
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
	concurrency  = 10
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

// Hosts returns a copy of the original three groups in report order.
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

// ViaExcept tests a mixed profile. Built-in names in directHosts also
// cover their subdomains. Custom names are always exact matches.
func ViaExcept(ctx context.Context, services []string, rounds int, addr string, directHosts []string) Report {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || ap.Addr() != netip.MustParseAddr("127.0.0.1") || ap.Port() == 0 {
		return Report{Results: []Result{}}
	}
	transport := newTransport()
	route(transport, ap, directHosts)
	ctx = context.WithValue(ctx, tunnelKey{}, ap)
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
			if domain != "" && (host == domain || strings.HasSuffix(host, "."+domain) && profiles.CustomHost("site:"+domain) == "") {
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

// Batches counts the groups of probes that cannot run concurrently.
// Use the actual target list, including application checks and custom sites.
func Batches(services []string, symptoms map[string]string) int {
	count := len(selectedTargets(WithSymptoms(context.Background(), symptoms), services))
	return (count + concurrency - 1) / concurrency
}

func run(ctx context.Context, services []string, rounds int, transport http.RoundTripper) Report {
	selected := selectedTargets(ctx, services)
	client := probeClient(transport)
	var custom *http.Client
	if tr, ok := transport.(*http.Transport); ok && slices.ContainsFunc(selected, func(t endpoint) bool { return t.mediaType == siteProbe }) {
		guarded := customTransport(ctx, tr)
		defer guarded.CloseIdleConnections()
		custom = probeClient(guarded)
	}
	attempts := min(5, max(1, rounds))
	rows := make([]Result, len(selected))
	var wg sync.WaitGroup
	slots := make(chan struct{}, concurrency)
	tasks, history := schedule(ctx, selected)
	// Reserve a slot before launching a worker. Starting every goroutine at
	// once would let the Go scheduler reorder the queue.
dispatch:
	for pos, task := range tasks {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			break dispatch
		}
		wg.Go(func() {
			defer func() { <-slots }()
			i := task.index
			target := selected[i]
			c := client
			if target.mediaType == siteProbe && custom != nil {
				c = custom
			}
			start := time.Now()
			rows[i], _ = measure(ctx, c, target, attempts)
			// Smooth per-attempt costs so an endpoint alternating between a
			// slow and a fast route does not drop to the back after one reply.
			elapsed := time.Since(start) / time.Duration(attempts)
			if task.cost > 0 {
				elapsed = (2*elapsed + task.cost) / 3
			}
			tasks[pos].cost = elapsed
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return Report{Results: []Result{}}
	}
	if history != nil {
		measured := make(durations, len(selected))
		for _, task := range tasks {
			measured[selected[task.index]] = task.cost
		}
		history.Store(&measured)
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
	for i := 0; i < rounds && ctx.Err() == nil; i++ {
		start := time.Now()
		problem := check(ctx, client, target)
		ms := max(1, int(time.Since(start).Milliseconds()))
		if problem.code == "" {
			times = append(times, ms)
		} else {
			failed = append(failed, ms)
			problems = append(problems, problem)
		}
	}
	primary := primaryIssue(problems, false)
	ok := len(times) > rounds/2
	ms := median(times)
	code := ""
	if !ok {
		ms = median(failed)
		code = primary.code
	}
	if len(failed) == 0 {
		switch target.mediaType {
		case gatewayProbe:
			primary.text = "Discord Gateway HELLO"
		case tlsProbe:
			primary.text = "TLS"
		}
	}
	detail := resultDetail(len(times), rounds, primary)
	tail := 0
	if len(times) > 0 {
		tail = slices.Max(times)
	}
	return Result{Service: target.service, Kind: kind(target), Host: target.host, OK: ok, Ms: ms, Detail: detail, Problem: code,
		Attempts: len(times) + len(failed), Successes: len(times), TailMs: tail, PolicyInterrupted: ok && primary.refusalPriority() > 0}, problems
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
	if target.mediaType == gatewayProbe {
		return checkGateway(ctx, client, target)
	}
	method := http.MethodGet
	if target.mediaType == tlsProbe {
		method = http.MethodHead
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+target.host+target.path, nil)
	if err != nil {
		return issue{"invalid", "Ошибка адреса"}
	}
	resp, err := client.Do(req)
	if err != nil {
		return describe(err)
	}
	defer resp.Body.Close()
	kind, _, parseErr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if target.mediaType == tlsProbe {
		if resp.TLS == nil || len(resp.TLS.VerifiedChains) == 0 {
			return issue{"tls", "Ошибка сертификата TLS"}
		}
		return issue{}
	}
	// The symptom selects endpoints, never the meaning of a response.
	// An interstitial on the player or thumbnail is not proof of access.
	if denied := responseInterruption(req.URL, resp, kind); denied.code != "" {
		return denied
	}
	if resp.StatusCode != http.StatusOK {
		return issue{fmt.Sprintf("http_%d", resp.StatusCode), fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	// A headers-only response can succeed even on a broken connection.
	prefix, err := io.ReadAll(io.LimitReader(resp.Body, prefixLimit))
	if err != nil {
		return describe(err)
	}
	// A custom site may legitimately return plain text (or omit the
	// content type). Check it for portal and block notices before accepting
	// HTTP 200, without requiring the body to contain HTML markup.
	if target.mediaType == siteProbe && (kind == "text/plain" || kind == "") && len(prefix) > 0 {
		return checkPage(prefix, kind)
	}
	// Inspect a challenge served instead of the expected image or API
	// response before reporting a generic content type mismatch.
	if kind != "text/html" || (target.mediaType != "text/html" && target.mediaType != siteProbe) {
		if denied := interruptionBody(prefix, kind); denied.code != "" {
			return denied
		}
	}
	if (parseErr != nil || kind != target.mediaType) && target.mediaType != siteProbe {
		return issue{"content", "Неожиданный тип ответа"}
	}
	if len(prefix) == 0 {
		return issue{"empty", "Пустой ответ"}
	}
	if kind == "text/html" {
		return checkPage(prefix, kind)
	}
	if target.mediaType == siteProbe {
		return issue{}
	}
	switch target.mediaType {
	case "text/plain":
		if string(bytes.TrimSpace(prefix)) != "OK" {
			return issue{"content", "Неожиданный тип ответа"}
		}
		return issue{}
	case "application/json":
		var ping map[string]json.RawMessage
		if json.Unmarshal(prefix, &ping) != nil || ping == nil || ping["error"] != nil {
			return issue{"content", "Неожиданный тип ответа"}
		}
		return issue{}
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
// including a guard against large slowdowns, before comparing coverage,
// reliability and speed.
func Better(candidate, baseline Report) bool {
	if candidate.Total == 0 || candidate.Total != baseline.Total ||
		len(candidate.Results) != candidate.Total || len(baseline.Results) != baseline.Total {
		return false
	}
	stable, recovered := true, false
	for i, old := range baseline.Results {
		cur := candidate.Results[i] // Run always emits the same order, independent of timing.
		if cur.Service != old.Service || cur.Host != old.Host || cur.Kind != old.Kind {
			return false
		}
		// A faster median cannot offset a less reliable connection.
		if old.Attempts > 0 && (cur.Attempts < old.Attempts || cur.Successes*old.Attempts < old.Successes*cur.Attempts) {
			return false
		}
		if cur.OK && cur.Successes < cur.Attempts {
			stable = false
		}
		// In a three-round comparison, 3/3 replies beat 2/3 even without
		// a faster median. As in automatic tuning, require a 25-point gain.
		if old.OK && !old.PolicyInterrupted && old.Attempts >= 3 &&
			cur.Successes == cur.Attempts && (old.Attempts-old.Successes)*4 >= old.Attempts {
			recovered = true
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
	return stable && candidate.Passed > 0 && (recovered || gain >= 50 && gain*5 >= baseline.MedianMs)
}
