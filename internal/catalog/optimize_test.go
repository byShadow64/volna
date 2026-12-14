package catalog

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/byShadow64/volna/internal/dnsroute"
)

func TestOptimizeLatency(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		os, doh              [2]int
		wantMS, googleRounds int
	}{
		{"both thresholds", [2]int{80, 80}, [2]int{60, 60}, 60, 2},
		{"median across rounds", [2]int{120, 80}, [2]int{60, 30}, 45, 2},
		{"relative gain too small", [2]int{100, 100}, [2]int{80, 80}, 0, 1},
		{"absolute gain too small", [2]int{30, 30}, [2]int{11, 11}, 0, 1},
		{"healthy OS cache", [2]int{150, 2}, [2]int{35, 18}, 0, 2},
		{"one fast round", [2]int{100, 100}, [2]int{2, 95}, 0, 2},
		{"unstable response", [2]int{900, 900}, [2]int{8, 460}, 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var sys, google, calls atomic.Int32
				os := func(ctx context.Context, network, host string) ([]netip.Addr, error) {
					name, absolute := strings.CutSuffix(host, ".")
					if network != "ip" || !absolute || !slices.Contains(aiSamples, name) {
						t.Errorf("unexpected system query %s / %s", network, host)
					}
					round := int(sys.Add(1)-1) / len(aiSamples)
					time.Sleep(time.Duration(tc.os[round]) * time.Millisecond)
					return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
				}
				doh := func(ctx context.Context, provider, host string) (time.Duration, bool) {
					calls.Add(1)
					if provider != "google" {
						return time.Millisecond, false
					}
					round := int(google.Add(1)-1) / len(aiSamples)
					return time.Duration(tc.doh[round]) * time.Millisecond, true
				}
				got, err := optimizeWith(t.Context(), map[string]string{"ai": "auto"}, doh, os)
				want := Plan{}
				if tc.wantMS > 0 {
					want["ai"] = Result{Provider: "google", Passed: 10, Total: 10, Ms: tc.wantMS}
				}
				// Only Google passes the first round. When its measured
				// gain is too small even that provider needs no second try.
				count := tc.googleRounds * len(aiSamples)
				wantCalls := (len(dnsroute.AutomaticProviders())-1)*len(aiSamples) + count
				if err != nil || !maps.Equal(got, want) || sys.Load() != 10 || int(google.Load()) != count || int(calls.Load()) != wantCalls {
					t.Fatal(got, err, sys.Load(), google.Load(), calls.Load())
				}
			})
		})
	}
}

func TestAIExplicitSelection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		rounds int
		fail   bool
	}{
		{"check", 1, false},
		{"tune", 2, false},
		{"loss in confirmation round", 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			choices := map[string]string{"ai": "quad9"}
			var mu sync.Mutex
			calls := make(map[string]int)
			doh := func(_ context.Context, provider, host string) (time.Duration, bool) {
				mu.Lock()
				defer mu.Unlock()
				if provider != "quad9" || !slices.Contains(aiSamples, host) {
					t.Errorf("unexpected manual query %s / %s", provider, host)
				}
				if calls[host] == 1 && len(calls) != len(aiSamples) {
					t.Error("second round started before all names were queried")
				}
				calls[host]++
				return time.Millisecond, !(tc.fail && host == "aistudio.google.com" && calls[host] == 2)
			}
			var plan Plan
			var err error
			if tc.rounds == 1 {
				plan, err = selectWith(t.Context(), choices, doh)
			} else {
				plan, err = optimizeWith(t.Context(), choices, doh, func(context.Context, string, string) ([]netip.Addr, error) {
					t.Error("manual DNS selection triggered a system lookup")
					return nil, nil
				})
			}
			for _, name := range aiSamples {
				if calls[name] != tc.rounds {
					t.Errorf("%s measured %d times", name, calls[name])
				}
			}
			want := Plan{}
			if !tc.fail {
				n := tc.rounds * len(aiSamples)
				want["ai"] = Result{Provider: "quad9", Passed: n, Total: n, Ms: 1}
			}
			if err != nil || !maps.Equal(plan, want) {
				t.Fatal(plan, err)
			}
		})
	}
}

func TestOptimizeProtectsEachWorkingName(t *testing.T) {
	for _, protected := range aiSamples {
		for _, missing := range []bool{false, true} {
			synctest.Test(t, func(t *testing.T) {
				// A better median or a missed OS answer on another name must
				// never hide a repeatable slowdown on the protected name.
				var skipped atomic.Bool
				os := func(_ context.Context, _, host string) ([]netip.Addr, error) {
					if host != protected+"." {
						if missing && !skipped.Swap(true) {
							return nil, errors.New("unavailable")
						}
						time.Sleep(300 * time.Millisecond)
					} else {
						time.Sleep(20 * time.Millisecond)
					}
					return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
				}
				doh := func(_ context.Context, provider, host string) (time.Duration, bool) {
					var protectedMS, otherMS int
					switch provider {
					case "google":
						protectedMS, otherMS = 120, 10 // Fastest overall, but 6x slower on one name.
					case "cloudflare":
						protectedMS, otherMS = 20, 120
					case "quad9":
						protectedMS, otherMS = 135, 15 // Unsuitable as backup, too.
					case "adguard":
						protectedMS, otherMS = 25, 145
					default:
						return 0, false
					}
					if host == protected {
						return time.Duration(protectedMS) * time.Millisecond, true
					}
					return time.Duration(otherMS) * time.Millisecond, true
				}
				got, err := optimizeWith(t.Context(), map[string]string{"ai": "auto"}, doh, os)
				want := Plan{"ai": {Provider: "cloudflare", Backup: "adguard", Ms: 120, Passed: 10, Total: 10}}
				if err != nil || !maps.Equal(got, want) {
					t.Fatalf("protected %s, one missing OS answer: %t, got %v, error %v", protected, missing, got, err)
				}
			})
		}
	}
}

func TestOptimizeRepeatedSlowdown(t *testing.T) {
	for _, tc := range []struct {
		name              string
		os, first, second int
		want              bool
	}{
		{"steady slowdown", 20, 80, 80, false},
		{"isolated spike", 20, 100, 25, true},
		{"small absolute change", 20, 79, 79, true},
		{"small relative change", 400, 490, 490, true},
		{"both thresholds", 400, 500, 500, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answers := func(first, second int) []sampleResult {
				return []sampleResult{
					{time.Duration(first) * time.Millisecond, true}, {time.Millisecond, true},
					{time.Duration(second) * time.Millisecond, true}, {time.Millisecond, true},
				}
			}
			category := Category{samples: []string{"github.com", "gitlab.com"}}
			candidate := dnsTrial{category: category, provider: "google", answers: answers(tc.first, tc.second)}
			os := dnsTrial{category: category, answers: answers(tc.os, tc.os)}
			os.answers[1].elapsed, os.answers[3].elapsed = time.Second, time.Second
			if got := candidate.improves(&os); got != tc.want {
				t.Fatalf("improves = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestOptimizeThresholdsUseMeasuredDurations(t *testing.T) {
	trial := func(micros int) *dnsTrial {
		answer := sampleResult{time.Duration(micros) * time.Microsecond, true}
		return &dnsTrial{category: Category{samples: []string{"example.com"}}, answers: []sampleResult{answer, answer}}
	}
	for _, tc := range []struct {
		baseline, candidate int
		want                bool
	}{
		{79_600, 59_900, false}, // Only 19.7 ms, shown as 80 and 60 ms.
		{80_400, 60_350, false}, // More than 20 ms, less than 25 percent.
		{80_000, 60_000, true},
		{81_000, 60_750, true}, // Exactly 25 percent, shown as 81 and 61 ms.
	} {
		if got := trial(tc.candidate).improves(trial(tc.baseline)); got != tc.want {
			t.Errorf("%d -> %d microseconds, got %v, want %v", tc.baseline, tc.candidate, got, tc.want)
		}
	}
}

func TestOptimizeAvailabilityAndManualIsolation(t *testing.T) {
	// The test assumes a fast system cache. Scheduling delays on loaded
	// runners must not turn it into a slower baseline.
	synctest.Test(t, verifyAvailabilityAndManualIsolation)
}

func verifyAvailabilityAndManualIsolation(t *testing.T) {
	choices := map[string]string{"ai": "auto", "video": "auto", "dev": "auto", "chat": "mullvad", "games": "quad9"}
	var mu sync.Mutex
	seen := map[string]int{}
	count := func(key string) int {
		mu.Lock()
		defer mu.Unlock()
		seen[key]++
		return seen[key]
	}
	os := func(ctx context.Context, network, host string) ([]netip.Addr, error) {
		count("system " + host)
		switch host {
		case "www.perplexity.ai.":
			return []netip.Addr{netip.MustParseAddr("::ffff:127.0.0.1")}, nil
		case "chatgpt.com.", "claude.ai.", "gemini.google.com.", "aistudio.google.com.", "www.youtube.com.", "i.ytimg.com.":
			return []netip.Addr{netip.MustParseAddr("2606:4700:4700::1111")}, nil
		case "github.com.", "gitlab.com.":
			return nil, errors.New("unavailable")
		}
		t.Errorf("manual category leaked to the system lookup: %s", host)
		return nil, nil
	}
	doh := func(ctx context.Context, provider, host string) (time.Duration, bool) {
		n := count(provider + " " + host)
		switch host {
		case "chatgpt.com", "claude.ai", "gemini.google.com", "aistudio.google.com", "www.perplexity.ai":
			switch provider {
			case "google":
				return time.Millisecond, host != "gemini.google.com" || n == 1 // One loss.
			case "adguard":
				if host == "www.perplexity.ai" && n == 2 {
					return time.Second, true // A spike hidden by the median.
				}
				return time.Millisecond, true
			case "cloudflare", "quad9":
				return 25 * time.Millisecond, true
			}
		case "www.youtube.com", "i.ytimg.com":
			return 20 * time.Millisecond, true // The OS is already faster.
		case "github.com", "gitlab.com":
			return time.Millisecond, host == "github.com" // No full coverage.
		case "discord.com", "web.telegram.org":
			if provider != "mullvad" {
				t.Errorf("wrong manual operator %q", provider)
			}
			return 300 * time.Millisecond, true
		case "store.steampowered.com", "store.epicgames.com":
			if provider != "quad9" {
				t.Errorf("wrong manual operator %q", provider)
			}
			return time.Millisecond, n == 1
		default:
			t.Errorf("unexpected DoH query %q", host)
		}
		return 0, false
	}
	got, err := optimizeWith(t.Context(), choices, doh, os)
	want := Plan{
		"ai":   {Provider: "cloudflare", Backup: "quad9", Ms: 25, Passed: 10, Total: 10},
		"chat": {Provider: "mullvad", Ms: 300, Passed: 4, Total: 4},
	}
	wantNames := (len(aiSamples)+2+2)*(len(dnsroute.AutomaticProviders())+1) + 2 + 2
	if err != nil || got.Validate() != nil || !maps.Equal(got, want) || len(seen) != wantNames {
		t.Fatal(got, err, seen)
	}
	for key, n := range seen {
		provider, host, _ := strings.Cut(key, " ")
		wantRounds := 2
		if host == "github.com" || host == "gitlab.com" || host == "www.youtube.com" || host == "i.ytimg.com" ||
			(slices.Contains(aiSamples, host) && !slices.Contains([]string{"google", "cloudflare", "quad9", "adguard"}, provider)) {
			// Missed sample (dev, AI) or faster system baseline (video).
			wantRounds = 1
		}
		if n != wantRounds {
			t.Errorf("%s measured %d times, want %d", key, n, wantRounds)
		}
	}
}

func TestOptimizeSystemAnswers(t *testing.T) {
	for _, tc := range []struct {
		ips string
		ok  bool
	}{
		{"", false},
		{"10.0.0.1", false},
		{"8.8.8.8 192.168.1.1", false},
		{"::ffff:100.64.0.1", false},
		{"8.8.8.8 2606:4700:4700::1111", true},
	} {
		lookup := systemMeasurement(func(context.Context, string, string) ([]netip.Addr, error) {
			var ips []netip.Addr
			for _, ip := range strings.Fields(tc.ips) {
				ips = append(ips, netip.MustParseAddr(ip))
			}
			return ips, nil
		})
		if _, ok := lookup(t.Context(), "", "example.com"); ok != tc.ok {
			t.Error(tc.ips, ok)
		}
	}
}

func TestOptimizeTimeoutsAndCancellation(t *testing.T) {
	choices := make(map[string]string)
	perRound := 0
	for _, c := range Categories {
		choices[c.ID] = "auto"
		perRound += sampleCount(c.ID) * (1 + len(dnsroute.AutomaticProviders()))
	}
	for _, stop := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var calls, active, peak atomic.Int32
			block := func(ctx context.Context) {
				n := active.Add(1)
				defer active.Add(-1)
				for old := peak.Load(); n > old; old = peak.Load() {
					if peak.CompareAndSwap(old, n) {
						break
					}
				}
				if calls.Add(1) == maxConcurrent && stop {
					cancel()
				}
				<-ctx.Done()
			}
			start := time.Now()
			got, err := optimizeWith(ctx, choices, func(ctx context.Context, provider, host string) (time.Duration, bool) {
				block(ctx)
				return time.Millisecond, true // Late results must not count.
			}, func(ctx context.Context, network, host string) ([]netip.Addr, error) {
				block(ctx)
				return nil, ctx.Err()
			})
			if active.Load() != 0 || peak.Load() != maxConcurrent {
				t.Fatal(active.Load(), peak.Load())
			}
			if stop {
				if got != nil || !errors.Is(err, context.Canceled) || calls.Load() != maxConcurrent || time.Since(start) != 0 {
					t.Fatal(got, err, calls.Load(), time.Since(start))
				}
				return
			}
			// Every automatic candidate gets at least one attempt in each
			// category. Already started calls may finish in any order.
			// The system must still receive both rounds in full.
			confirm := perRound / (1 + len(dnsroute.AutomaticProviders()))
			minCalls := len(choices)*len(dnsroute.AutomaticProviders()) + 2*confirm
			oldTime := selectionBudget(perRound) + selectionBudget(confirm)
			t.Logf("all DNS servers offline: %d attempts in %v, previously %d in %v", calls.Load(), time.Since(start), perRound+confirm, oldTime)
			if err != nil || len(got) != 0 || int(calls.Load()) < minCalls || int(calls.Load()) >= perRound+confirm ||
				time.Since(start) >= oldTime {
				t.Fatal(got, err, calls.Load(), time.Since(start))
			}
		})
	}
}

func TestOptimizeRejectsInvalidOrCancelled(t *testing.T) {
	if plan, err := Optimize(t.Context(), map[string]string{"ai": "unknown"}); plan != nil || err == nil {
		t.Fatal(plan, err)
	}
	if plan, err := Optimize(canceled(t.Context()), map[string]string{"ai": "auto"}); plan != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(plan, err)
	}
}

func TestTimeoutIsScopedToProviderAndCategory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		choices := map[string]string{"ai": "auto", "video": "auto", "chat": "auto", "dev": "auto", "games": "google"}
		var mu sync.Mutex
		seen := map[string]int{}
		count := func(provider, name string) {
			mu.Lock()
			defer mu.Unlock()
			seen[provider+" "+name]++
		}
		system := func(ctx context.Context, _, name string) ([]netip.Addr, error) {
			count("system", strings.TrimSuffix(name, "."))
			<-ctx.Done()
			return nil, ctx.Err()
		}
		doh := func(ctx context.Context, provider, name string) (time.Duration, bool) {
			count(provider, name)
			if provider == "google" && (name == "www.youtube.com" || name == "i.ytimg.com") {
				return time.Millisecond, true
			}
			<-ctx.Done()
			return time.Millisecond, true // A late positive answer cannot win.
		}
		got, err := optimizeWith(t.Context(), choices, doh, system)
		want := Plan{"video": {Provider: "google", Passed: 4, Total: 4, Ms: 1}}
		if err != nil || !maps.Equal(got, want) {
			t.Fatalf("a sibling timeout discarded a valid provider: %v / %v", got, err)
		}
		for _, c := range Categories {
			for i, name := range c.samples {
				if c.ID == "games" {
					if seen["system "+name] != 0 || seen["google "+name] != 2 {
						t.Errorf("incomplete or leaked manual lookup: %s", name)
					}
					continue
				}
				if seen["system "+name] != 2 {
					t.Errorf("missing system baseline for %s", name)
				}
				if i == 0 {
					for _, id := range dnsroute.AutomaticProviders() {
						if seen[id+" "+name] == 0 {
							t.Errorf("missing first trial for %s on %s", id, c.ID)
						}
					}
				}
			}
		}
	})
}
