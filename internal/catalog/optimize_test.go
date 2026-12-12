package catalog

import (
	"context"
	"errors"
	"maps"
	"net/netip"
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
		name    string
		os, doh [2]int
		wantMS  int
	}{
		{"both thresholds", [2]int{80, 80}, [2]int{60, 60}, 60},
		{"median across rounds", [2]int{120, 80}, [2]int{60, 30}, 45},
		{"relative gain too small", [2]int{100, 100}, [2]int{80, 80}, 0},
		{"absolute gain too small", [2]int{30, 30}, [2]int{11, 11}, 0},
		{"healthy OS cache", [2]int{150, 2}, [2]int{35, 18}, 0},
		{"one fast round", [2]int{100, 100}, [2]int{2, 95}, 0},
		{"unstable response", [2]int{900, 900}, [2]int{8, 460}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var sys, google, calls atomic.Int32
				os := func(ctx context.Context, network, host string) ([]netip.Addr, error) {
					if network != "ip" || host != "chatgpt.com." && host != "claude.ai." {
						t.Errorf("unexpected system query %s / %s", network, host)
					}
					round := (sys.Add(1) - 1) / 2
					time.Sleep(time.Duration(tc.os[round]) * time.Millisecond)
					return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
				}
				doh := func(ctx context.Context, provider, host string) (time.Duration, bool) {
					calls.Add(1)
					if provider != "google" {
						return time.Millisecond, false
					}
					round := (google.Add(1) - 1) / 2
					return time.Duration(tc.doh[round]) * time.Millisecond, true
				}
				got, err := optimizeWith(t.Context(), map[string]string{"ai": "auto"}, doh, os)
				want := Plan{}
				if tc.wantMS > 0 {
					want["ai"] = Result{Provider: "google", Passed: 4, Total: 4, Ms: tc.wantMS}
				}
				if err != nil || !maps.Equal(got, want) || sys.Load() != 4 || google.Load() != 4 || int(calls.Load()) != len(dnsroute.Providers())*4 {
					t.Fatal(got, err, sys.Load(), google.Load(), calls.Load())
				}
			})
		})
	}
}

func TestOptimizeAvailabilityAndManualIsolation(t *testing.T) {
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
		case "claude.ai.":
			return []netip.Addr{netip.MustParseAddr("::ffff:127.0.0.1")}, nil
		case "chatgpt.com.", "www.youtube.com.", "i.ytimg.com.":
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
		case "chatgpt.com", "claude.ai":
			switch provider {
			case "google":
				return time.Millisecond, host != "claude.ai" || n == 1 // One loss.
			case "adguard":
				if host == "claude.ai" && n == 2 {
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
		"ai":   {Provider: "cloudflare", Backup: "quad9", Ms: 25, Passed: 4, Total: 4},
		"chat": {Provider: "mullvad", Ms: 300, Passed: 4, Total: 4},
	}
	if err != nil || got.Validate() != nil || !maps.Equal(got, want) || len(seen) != 2*(3*(len(dnsroute.Providers())+1)+2) {
		t.Fatal(got, err, seen)
	}
	for key, n := range seen {
		if n != 2 {
			t.Errorf("%s measured %d times", key, n)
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
	for _, c := range Categories {
		choices[c.ID] = "auto"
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
			perRound := 2 * len(choices) * (1 + len(dnsroute.Providers()))
			if err != nil || len(got) != 0 || int(calls.Load()) != 2*perRound || time.Since(start) != 2*selectionBudget(perRound) {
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
