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

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

// A DNS server useful for GitHub and GitLab alone must not qualify for
// Cursor. Preserve category coverage even when the desired service is fast.
func TestCursorSelectionAndIsolation(t *testing.T) {
	services := []string{"cursor", "site:custom.example.org"}
	ctx := WithServices(t.Context(), services)
	services[0] = "github" // the running comparison owns its own immutable target set
	var mu sync.Mutex
	calls := map[string]int{}
	names := []string{"cursor.com", "api2.cursor.sh", "github.com", "gitlab.com"}
	mark := func(id, name string) {
		if !slices.Contains(names, name) {
			t.Errorf("unexpected target %s", name)
		}
		mu.Lock()
		defer mu.Unlock()
		calls[id+" "+name]++
	}
	system := func(_ context.Context, _, name string) ([]netip.Addr, error) {
		mark("system", strings.TrimSuffix(name, "."))
		return nil, errors.New("offline")
	}
	doh := func(_ context.Context, id, host string) (time.Duration, bool) {
		mark(id, host)
		switch id {
		case "google":
			return time.Millisecond, host != "api2.cursor.sh"
		case "quad9":
			return 2 * time.Millisecond, host != "gitlab.com"
		case "cloudflare":
			if host == "api2.cursor.sh" || host == "cursor.com" {
				return 8 * time.Millisecond, true
			}
			return 60 * time.Millisecond, true
		case "adguard":
			return 20 * time.Millisecond, true
		}
		return 0, false
	}
	got, err := optimizeWith(ctx, map[string]string{"dev": "auto"}, doh, system)
	// The full category median is lower on AdGuard. Cloudflare wins the
	// selected hosts. Both resolvers must still pass every name twice.
	want := Plan{"dev": {Provider: "cloudflare", Backup: "adguard", Ms: 34, Passed: 8, Total: 8}}
	if err != nil || !maps.Equal(got, want) || OptimizeTotal(ctx, "dev") != 8 || OptimizeTotal(t.Context(), "dev") != 4 {
		t.Fatalf("unexpected Cursor result %v, %v", got, err)
	}
	for _, id := range append(slices.Clone(autoProviders), "system") {
		for _, host := range names {
			n := 1
			if id == "system" || id == "cloudflare" || id == "adguard" {
				n = 2
			}
			if got := calls[id+" "+host]; got != n {
				t.Errorf("%s %s got %d calls want %d", id, host, got, n)
			}
		}
	}

	// Even if passed a tune context, a separate Catalog.Select remains an
	// independent check using only the two standard names.
	clear(calls)
	preview, err := selectWith(ctx, map[string]string{"dev": "google"}, doh)
	if err != nil || preview["dev"].Total != 2 || !maps.Equal(calls, map[string]int{"google github.com": 1, "google gitlab.com": 1}) {
		t.Fatal(preview, calls, err)
	}
	clear(calls)
	got, err = optimizeWith(ctx, map[string]string{"dev": "google"}, doh, system)
	if err != nil || len(got) != 0 || len(calls) != 4 {
		t.Fatal("a manual choice leaked, accepted a partial answer or activated a backup", got, calls, err)
	}
	for _, host := range names {
		if calls["google "+host] != 2 {
			t.Fatal(calls)
		}
	}
}

func TestDNSSecondBaselineLossReopensDeferredCandidates(t *testing.T) {
	for _, stop := range []string{"", "system", "deferred"} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(WithServices(t.Context(), []string{"cursor"}))
			defer cancel()
			var sys, google atomic.Int32
			system := func(_ context.Context, _, host string) ([]netip.Addr, error) {
				if sys.Add(1) > 4 && host == "api2.cursor.sh." {
					if stop == "system" {
						cancel()
					}
					return nil, errors.New("second pass failed")
				}
				return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
			}
			doh := func(_ context.Context, id, host string) (time.Duration, bool) {
				if id != "google" {
					return 0, false
				}
				if google.Add(1) > 4 {
					if sys.Load() != 8 {
						t.Error("confirmed before the system result was known")
					}
					if stop == "deferred" {
						cancel()
					}
				}
				return 5 * time.Millisecond, true
			}
			got, err := optimizeWith(ctx, map[string]string{"dev": "auto"}, doh, system)
			if stop != "" {
				if got != nil || !errors.Is(err, context.Canceled) {
					t.Fatal(got, err)
				}
				return
			}
			if err != nil || google.Load() != 8 || sys.Load() != 8 || got["dev"] != (Result{Provider: "google", Passed: 8, Total: 8, Ms: 5}) {
				t.Fatal(got, err, sys.Load(), google.Load())
			}
		})
	}
}

func TestDNSColdCostWithHealthySystem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		choices := map[string]string{"chat": "auto", "ai": "auto", "video": "auto", "dev": "auto", "games": "auto"}
		ctx := WithServices(t.Context(), []string{"youtube", "discord", "ai"})
		var n atomic.Int32
		system := func(context.Context, string, string) ([]netip.Addr, error) {
			n.Add(1)
			return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
		}
		doh := func(context.Context, string, string) (time.Duration, bool) {
			n.Add(1)
			return 10 * time.Millisecond, true
		}
		got, err := optimizeWith(ctx, choices, doh, system)
		// 13 reference names plus the Discord CDN. Each reference is
		// measured by all providers once and by the system twice.
		want := 14 * (len(autoProviders) + 2)
		if err != nil || len(got) != 0 || int(n.Load()) != want {
			t.Fatal(got, err, n.Load())
		}
		t.Logf("healthy system cache: %d DNS samples with %d hosts, down from %d with 13", n.Load(), 14, 2*13*(len(autoProviders)+1))
	})
}

// The development pair slows down, while the video pair is healthy. Do not
// repeat video, system or explicit DNS checks in unrelated categories.
func TestDNSHistoryExpansionScope(t *testing.T) {
	for _, scenario := range []string{"stable", "slower", "lost", "nothing left", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			pair := Result{Provider: "google", Backup: "cloudflare", Ms: 10}
			prior := Plan{"video": pair, "dev": pair}
			ctx, cancel := context.WithCancel(WithPreviousDNS(WithServices(t.Context(), []string{"cursor", "youtube"}), prior))
			defer cancel()
			clear(prior)
			var video, manual, extra atomic.Int32
			os := func(_ context.Context, _, host string) ([]netip.Addr, error) {
				if host == "www.youtube.com." || host == "i.ytimg.com." {
					video.Add(1)
				}
				return nil, errors.New("offline")
			}
			doh := func(_ context.Context, id, host string) (time.Duration, bool) {
				switch host {
				case "www.youtube.com", "i.ytimg.com":
					video.Add(1)
				case "store.steampowered.com", "store.epicgames.com":
					if id != "quad9" {
						t.Errorf("unexpected game query to %s", id)
					}
					manual.Add(1)
				default:
					if id == "quad9" {
						extra.Add(1)
						if scenario == "cancel" {
							cancel()
						}
						return time.Millisecond, scenario != "nothing left"
					}
					if scenario == "nothing left" || (scenario == "lost" || scenario == "cancel") && id == "google" {
						return 0, false
					}
					if scenario == "slower" {
						if id == "google" {
							return 70 * time.Millisecond, true
						}
						if id == "cloudflare" {
							return 80 * time.Millisecond, true
						}
					}
				}
				if id == "google" {
					return 10 * time.Millisecond, true
				}
				return 12 * time.Millisecond, id == "cloudflare" || id == "quad9"
			}
			got, err := optimizeWith(ctx, map[string]string{"video": "auto", "dev": "auto", "games": "quad9"}, doh, os)
			if scenario == "cancel" {
				if got != nil || !errors.Is(err, context.Canceled) {
					t.Fatal(got, err)
				}
				return
			}
			wantCalls, want := int32(8), "quad9"
			switch scenario {
			case "stable":
				wantCalls, want = 0, "google"
			case "nothing left":
				wantCalls, want = 4, ""
			}
			if err != nil || video.Load() != 12 || manual.Load() != 4 || extra.Load() != wantCalls ||
				got["video"].Provider != "google" || got["dev"].Provider != want || got["games"].Provider != "quad9" {
				t.Fatal(got, err, video.Load(), manual.Load(), extra.Load())
			}
		})
	}
}

func TestPreviousDNSIgnoresSmallLatencyReversals(t *testing.T) {
	for _, tc := range []struct {
		old, alternative int
		expand           bool
	}{
		{15, 14, false},   // ordinary jitter
		{80, 61, false},   // 19 ms
		{120, 100, false}, // 20 ms but less than 25 percent
		{80, 60, true},    // both thresholds reached
	} {
		previous := Result{Provider: "cloudflare", Backup: "google", Ms: tc.old}
		ctx := WithPreviousDNS(WithServices(t.Context(), []string{"youtube"}), Plan{"video": previous})
		var other atomic.Int32
		got, err := optimizeWith(ctx, map[string]string{"video": "auto"}, func(_ context.Context, id, host string) (time.Duration, bool) {
			switch id {
			case "google":
				return time.Duration(tc.alternative) * time.Millisecond, true
			case "cloudflare":
				return time.Duration(tc.old) * time.Millisecond, true
			}
			other.Add(1)
			return 0, false
		}, func(context.Context, string, string) ([]netip.Addr, error) {
			return nil, errors.New("offline")
		})
		primary, backup := previous.Provider, previous.Backup
		if tc.expand {
			primary, backup = backup, primary
		}
		if err != nil || got["video"].Provider != primary || got["video"].Backup != backup || (other.Load() > 0) != tc.expand {
			t.Fatalf("previous %d ms, alternative %d ms: plan %v, expanded %d calls, error %v", tc.old, tc.alternative, got, other.Load(), err)
		}
	}
}

// A combined selection exercises every supported application endpoint.
// Each built-in probe must belong to exactly one category. User-defined
// hosts, including extra directory entries, cannot become automatic samples.
func TestFullServiceSelectionTargets(t *testing.T) {
	services := []string{"youtube", "discord", "chatgpt", "claude", "gemini", "studio", "perplexity", "telegram", "github", "gitlab", "npm", "pypi", "cursor", "copilot", "steam", "epic", "gog", "site:custom.example.org"}
	symptoms := make(map[string]string)
	for _, id := range services {
		symptoms[id] = "app"
	}
	ctx := WithServices(probe.WithSymptoms(t.Context(), symptoms), services)
	seen := map[string]bool{}
	for _, category := range trialCategories(ctx) {
		if category.focus == 0 || OptimizeTotal(ctx, category.ID) != len(category.samples)*2 {
			t.Fatalf("unmeasured category %s", category.ID)
		}
		for _, host := range category.samples {
			if seen[host] || profiles.CategoryID(profiles.Owner(host)) != category.ID {
				t.Fatalf("duplicate or misclassified %s in %s", host, category.ID)
			}
			seen[host] = true
		}
	}
	hosts := probe.AllHosts()
	if len(seen) != len(hosts) {
		t.Fatalf("measured %d built-in names, expected %d", len(seen), len(hosts))
	}
	for _, host := range hosts {
		if !seen[host] {
			t.Errorf("missing %s", host)
		}
	}
	t.Logf("all services + app symptoms: %d DNS samples at most in a full two-round comparison", len(seen)*(1+len(autoProviders))*2)
}
