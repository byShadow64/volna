package catalog

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/dnsroute"
)

var aiSamples = []string{"chatgpt.com", "claude.ai", "gemini.google.com", "aistudio.google.com", "www.perplexity.ai"}

func sampleCount(id string) int {
	if id == "ai" {
		return len(aiSamples)
	}
	return 2
}

func TestCategoryScope(t *testing.T) {
	plan := Plan{"ai": {Provider: "quad9"}, "chat": {Provider: "google"}, "video": {Provider: "auto"}}
	for _, host := range append(slices.Clone(aiSamples), "API.OPENAI.COM.") {
		if plan.Provider(host) != "quad9" {
			t.Errorf("missing AI service %q", host)
		}
	}
	for _, host := range []string{"web.telegram.org", "t.me", "cdn.discordapp.com", "discord.com"} {
		if plan.Provider(host) != "google" {
			t.Errorf("missing chat service %q", host)
		}
	}
	for _, host := range []string{"google.com", "googleapis.com", "youtube.com", "github.com", "steampowered.com",
		"notchatgpt.com", "chatgpt.com.invalid", "chatgpt.com:443", "https://api.chatgpt.com", "x..chatgpt.com",
		".chatgpt.com", "-invalid.chatgpt.com", "user@a.chatgpt.com", "chatgpt.com..", "127.0.0.1"} {
		if p := plan.Provider(host); p != "" {
			t.Errorf("%s matched %q", p, host)
		}
	}
	domains := plan.Domains()
	if !slices.Contains(domains, "chatgpt.com") || !slices.Contains(domains, "discord.com") ||
		slices.Contains(domains, "youtube.com") || !slices.Equal(domains, plan.Domains()) {
		t.Fatal(domains)
	}
	domains[0] = "changed"
	if plan.Domains()[0] == "changed" {
		t.Fatal("returned mutable category storage")
	}
}

func TestCatalogDisjoint(t *testing.T) {
	for _, c := range Categories {
		if len(c.samples) != sampleCount(c.ID) || c.ID == "ai" && !slices.Equal(c.samples, aiSamples) {
			t.Errorf("unexpected %s samples %v", c.ID, c.samples)
		}
		plan := Plan{c.ID: {Provider: "cloudflare"}}
		for _, sample := range c.samples {
			if plan.Provider(sample) == "" {
				t.Errorf("sample %q outside %s", sample, c.ID)
			}
		}
		for _, other := range Categories {
			if c.ID == other.ID {
				continue
			}
			for _, name := range other.Domains {
				if plan.Provider(name) != "" {
					t.Errorf("%q belongs to both %s and %s", name, c.ID, other.ID)
				}
			}
		}
	}
}

func TestInvalidChoices(t *testing.T) {
	for _, choices := range []map[string]string{nil, {}, {"ai": ""}, {"ai": "https://example.org"},
		{"ai": "auto", "example.org": "google"}, {"games": "Google"}} {
		if plan, err := selectWith(t.Context(), choices, nil); plan != nil || err == nil {
			t.Fatal(choices, plan, err)
		}
	}
}

func TestManualSelectionForEveryProvider(t *testing.T) {
	for _, id := range dnsroute.Providers() {
		t.Run(id, func(t *testing.T) {
			var calls atomic.Int32
			plan, err := selectWith(t.Context(), map[string]string{"chat": id}, func(ctx context.Context, provider, host string) (time.Duration, bool) {
				calls.Add(1)
				if provider != id || host != "discord.com" && host != "web.telegram.org" {
					t.Errorf("unexpected manual query %s / %s", provider, host)
				}
				return 10 * time.Millisecond, true
			})
			if err != nil || plan.Validate() != nil || calls.Load() != 2 || plan["chat"] != (Result{Provider: id, Passed: 2, Total: 2, Ms: 10}) || plan.Provider("t.me") != id {
				t.Fatal(plan, calls.Load(), err)
			}
		})
	}
}

func TestCoverageThenLatency(t *testing.T) {
	choices := map[string]string{"ai": "auto", "dev": "quad9"}
	wantCalls := make(map[string]int)
	for _, id := range dnsroute.AutomaticProviders() {
		wantCalls[id] = len(aiSamples)
	}
	wantCalls["quad9"] += 2 // Manual development category.
	var mu sync.Mutex
	calls := make(map[string]int)
	lookup := func(ctx context.Context, provider, host string) (time.Duration, bool) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > lookupTimeout {
			t.Error("DNS probe is missing a deadline")
		}
		mu.Lock()
		calls[provider]++
		mu.Unlock()
		if host == "github.com" || host == "gitlab.com" {
			if provider != "quad9" {
				t.Errorf("manual selection sent %s to %s", host, provider)
			}
			return time.Millisecond, true
		}
		if slices.Contains(aiSamples, host) {
			switch provider {
			case "google":
				return time.Millisecond, host != "www.perplexity.ai"
			case "cloudflare":
				return 29 * time.Millisecond, true
			case "quad9":
				if host == "chatgpt.com" {
					return 10 * time.Millisecond, true
				}
				if host == "claude.ai" {
					return 40 * time.Millisecond, true
				}
				return 25 * time.Millisecond, true
			default:
				return 35 * time.Millisecond, true
			}
		}
		t.Errorf("unexpected query %s / %s", provider, host)
		return 0, false
	}
	plan, err := selectWith(t.Context(), choices, lookup)
	if err != nil || len(plan) != 2 || plan["ai"] != (Result{Provider: "quad9", Backup: "cloudflare", Passed: 5, Total: 5, Ms: 25}) ||
		plan["dev"].Provider != "quad9" || plan["dev"].Backup != "" || !maps.Equal(calls, wantCalls) {
		t.Fatal(plan, calls, err)
	}
}

func TestStableTiesAndPartialAvailability(t *testing.T) {
	plan, err := selectWith(t.Context(), map[string]string{"video": "auto"}, func(ctx context.Context, provider, host string) (time.Duration, bool) {
		return 100 * time.Microsecond, host == "i.ytimg.com"
	})
	if err != nil || plan["video"] != (Result{Provider: "google", Passed: 1, Total: 2, Ms: 1}) {
		t.Fatal(plan, err)
	}
}

func TestPingMediansAndOrder(t *testing.T) {
	var want []Result
	for _, id := range dnsroute.Providers() {
		result := Result{Provider: id, Total: 3, Passed: 3, Ms: 14}
		switch id {
		case "cloudflare":
			result.Passed, result.Ms = 2, 22
		case "quad9":
			result.Passed, result.Ms = 1, 30
		case "adguard":
			result.Passed, result.Ms = 0, 0
		case "mullvad":
			result.Ms = 1
		}
		want = append(want, result)
	}
	var mu sync.Mutex
	calls := make(map[string]int)
	got, err := pingWith(t.Context(), func(ctx context.Context, provider, host string) (time.Duration, bool) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > lookupTimeout || host != "example.com" {
			t.Errorf("unexpected lookup %s / %s, deadline %v", provider, host, deadline)
		}
		mu.Lock()
		i := calls[provider]
		calls[provider]++
		mu.Unlock()
		switch provider {
		case "cloudflare", "quad9":
			return []time.Duration{14, 1, 30}[i] * time.Millisecond, i == 2 || i == 0 && provider == "cloudflare"
		case "adguard":
			return time.Millisecond, false
		case "mullvad":
			return time.Microsecond, true
		default:
			return []time.Duration{700, 10, 14}[i] * time.Millisecond, true
		}
	})
	if err != nil || !slices.Equal(got, want) || len(calls) != len(want) {
		t.Fatal(got, calls, err)
	}
	for _, result := range want {
		if calls[result.Provider] != 3 {
			t.Errorf("%s received %d lookups", result.Provider, calls[result.Provider])
		}
	}
}

func TestPingCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	count := int32(min(maxConcurrent, len(dnsroute.Providers())))
	var calls atomic.Int32
	got, err := pingWith(ctx, func(ctx context.Context, provider, host string) (time.Duration, bool) {
		if calls.Add(1) == count {
			cancel()
		}
		<-ctx.Done()
		return time.Millisecond, true
	})
	if got != nil || !errors.Is(err, context.Canceled) || calls.Load() != count {
		t.Fatal(got, calls.Load(), err)
	}
}

func TestNoPartialPlan(t *testing.T) {
	for _, mode := range []string{"auto", "google"} {
		plan, err := selectWith(t.Context(), map[string]string{"chat": mode, "games": "quad9"}, func(ctx context.Context, provider, host string) (time.Duration, bool) {
			return time.Millisecond, provider == "quad9" && strings.HasPrefix(host, "store.")
		})
		if plan != nil || err == nil || !strings.Contains(err.Error(), "Общение") {
			t.Fatal(plan, err)
		}
	}
}

func TestConcurrencyAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if plan, err := Select(canceled(ctx), map[string]string{"ai": "auto"}); plan != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(plan, err)
	}
	choices := make(map[string]string)
	for _, c := range Categories {
		choices[c.ID] = "auto"
	}
	var calls atomic.Int32
	started := make(chan struct{})
	lookup := func(ctx context.Context, provider, host string) (time.Duration, bool) {
		if calls.Add(1) == maxConcurrent {
			close(started)
		}
		<-ctx.Done()
		return 0, false
	}
	go func() {
		select {
		case <-started:
		case <-time.After(time.Second):
		}
		cancel()
	}()
	plan, err := selectWith(ctx, choices, lookup)
	if plan != nil || !errors.Is(err, context.Canceled) || calls.Load() != maxConcurrent {
		t.Fatal(plan, err, calls.Load())
	}
}

func canceled(ctx context.Context) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	return ctx
}

func TestBackupPerCategory(t *testing.T) {
	plan, err := selectWith(t.Context(), map[string]string{"ai": "auto", "chat": "auto", "video": "mullvad"},
		func(ctx context.Context, provider, host string) (time.Duration, bool) {
			if slices.Contains(aiSamples, host) {
				switch provider {
				case "google":
					return time.Millisecond, host == "claude.ai"
				case "adguard":
					return 36 * time.Millisecond, true
				case "controld":
					return 30 * time.Millisecond, true
				case "mullvad":
					return 21 * time.Millisecond, true
				}
				return 0, false
			}
			if host == "discord.com" || host == "web.telegram.org" {
				return time.Millisecond, provider == "adguard" || provider == "quad9" && host == "discord.com"
			}
			return time.Millisecond, true
		})
	if err != nil || plan.Validate() != nil {
		t.Fatal(plan, err)
	}
	ai := plan.Route("API.OPENAI.COM.")
	if ai.Primary != "mullvad" || ai.Backup != "controld" {
		t.Fatal(ai)
	}
	if chat := plan.Route("t.me"); chat.Primary != "adguard" || chat.Backup != "" {
		t.Fatal(chat)
	}
	if video := plan.Route("www.youtube.com"); video.Primary != "mullvad" || video.Backup != "" {
		t.Fatal(video)
	}
	if unknown := plan.Route("unselected.example.org"); unknown.Primary != "" || unknown.Backup != "" {
		t.Fatal(unknown)
	}
}

func TestValidateRoutes(t *testing.T) {
	for _, plan := range []Plan{
		{"ai": {Provider: "auto"}}, {"ai": {Provider: "google", Backup: "google"}},
		{"ai": {Provider: "google", Backup: "other"}}, {"ai": {Provider: "google", Backup: "auto"}},
		{"other": {Provider: "adguard"}}, {"chat": {Backup: "google"}},
	} {
		if plan.Validate() == nil {
			t.Errorf("accepted invalid plan %v", plan)
		}
	}
}

func TestCancelledDNSChecks(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := Ping(ctx); !errors.Is(err, context.Canceled) || r != nil {
		t.Fatalf("cancelled ping returned results %v %v", r, err)
	}
	if _, ok := measure(ctx, "quad9", "example.org"); ok {
		t.Fatal("cancelled lookup counted as successful")
	}
	if n := OptimizeTotal(t.Context(), "unknown"); n != 0 {
		t.Fatal("unknown category scheduled DNS requests", n)
	}
}

func TestDNSCancellationDuringFinalLookup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var started atomic.Int32
	plan, err := selectWith(ctx, map[string]string{"chat": "google"}, func(ctx context.Context, provider, host string) (time.Duration, bool) {
		if started.Add(1) == int32(sampleCount("chat")) {
			cancel()
		}
		return time.Millisecond, true
	})
	if plan != nil || !errors.Is(err, context.Canceled) || int(started.Load()) != sampleCount("chat") {
		t.Fatal("published partial plan after cancellation", plan, err)
	}
}
