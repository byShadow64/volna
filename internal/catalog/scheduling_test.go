//go:build go1.25

package catalog

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/byShadow64/volna/internal/dnsroute"
)

func selectionBudget(calls int) time.Duration {
	return time.Duration((calls+maxConcurrent-1)/maxConcurrent) * lookupTimeout
}

func TestParallelSampleTimeouts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wantCalls := len(dnsroute.AutomaticProviders()) * len(aiSamples)
		var calls atomic.Int32
		start := time.Now()
		plan, err := selectWith(t.Context(), map[string]string{"ai": "auto"}, func(ctx context.Context, provider, host string) (time.Duration, bool) {
			calls.Add(1)
			if provider == "cloudflare" {
				time.Sleep(45 * time.Millisecond)
				return 45 * time.Millisecond, true
			}
			<-ctx.Done()
			return 0, false
		})
		t.Logf("simulated DNS selection with only one responsive provider: %s", time.Since(start))
		if err != nil || plan["ai"] != (Result{Provider: "cloudflare", Passed: 5, Total: 5, Ms: 45}) || int(calls.Load()) != wantCalls || time.Since(start) > selectionBudget(wantCalls) {
			t.Fatalf("plan %v, error %v, calls %d", plan, err, calls.Load())
		}
	})
}

// Stalled requests must fill the pool without exceeding it. Count distinct
// lookup waves using a virtual clock, including a partially filled final wave.
func TestAllSelectionTimeouts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		choices := make(map[string]string)
		wantCalls := 0
		for _, c := range Categories {
			choices[c.ID] = "auto"
			wantCalls += sampleCount(c.ID) * len(dnsroute.AutomaticProviders())
			var active, calls atomic.Int32
			start := time.Now()
			plan, err := selectWith(t.Context(), choices, func(ctx context.Context, provider, host string) (time.Duration, bool) {
				calls.Add(1)
				if n := active.Add(1); n > maxConcurrent {
					t.Errorf("too many concurrent lookups: %d", n)
				}
				defer active.Add(-1)
				<-ctx.Done()
				return 0, false
			})
			if err == nil || plan != nil || int(calls.Load()) != wantCalls || active.Load() != 0 || time.Since(start) != selectionBudget(wantCalls) {
				t.Fatalf("%d categories: plan %v, error %v, calls %d, elapsed %s", len(choices), plan, err, calls.Load(), time.Since(start))
			}
		}
	})
}

func TestPingTimeouts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ids := dnsroute.Providers()
		var calls, active atomic.Int32
		start := time.Now()
		got, err := pingWith(t.Context(), func(ctx context.Context, provider, host string) (time.Duration, bool) {
			calls.Add(1)
			if n := active.Add(1); n > maxConcurrent {
				t.Errorf("too many concurrent pings: %d", n)
			}
			defer active.Add(-1)
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) != lookupTimeout {
				t.Error("queue time consumed the probe deadline")
			}
			<-ctx.Done()
			// A late positive answer must not count towards the median.
			return time.Millisecond, true
		})
		if err != nil || len(got) != len(ids) || int(calls.Load()) != len(ids)*3 || active.Load() != 0 || time.Since(start) > 3*selectionBudget(len(ids)) {
			t.Fatal(got, err, calls.Load(), time.Since(start))
		}
		for i, provider := range ids {
			if got[i] != (Result{Provider: provider, Total: 3}) {
				t.Fatal(got[i])
			}
		}
	})
}

// A failed provider in one run must not taint the next run. Check the
// complete plan when all categories contend for the same worker pool.
func TestRepeatedParallelSelection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ids := dnsroute.AutomaticProviders()
		choices := make(map[string]string)
		wantCalls := 0
		for _, category := range Categories {
			choices[category.ID] = "auto"
			wantCalls += sampleCount(category.ID) * len(ids)
		}
		for _, working := range ids {
			var active, peak, calls atomic.Int32
			plan, err := selectWith(t.Context(), choices, func(ctx context.Context, provider, host string) (time.Duration, bool) {
				n := active.Add(1)
				defer active.Add(-1)
				calls.Add(1)
				for old := peak.Load(); n > old; old = peak.Load() {
					if peak.CompareAndSwap(old, n) {
						break
					}
				}
				if provider == working {
					time.Sleep(40 * time.Millisecond)
					return 40 * time.Millisecond, true
				}
				if provider == "quad9" {
					// A result that arrives after the deadline must not win on latency.
					<-ctx.Done()
					return time.Millisecond, true
				}
				return time.Millisecond, false
			})
			if err != nil || len(plan) != len(Categories) || int(calls.Load()) != wantCalls || active.Load() != 0 || peak.Load() > maxConcurrent {
				t.Fatal(plan, err, calls.Load(), peak.Load())
			}
			for _, category := range Categories {
				n := sampleCount(category.ID)
				if got := plan[category.ID]; got != (Result{Provider: working, Passed: n, Total: n, Ms: 40}) {
					t.Errorf("%s: selected %+v, want %s", category.ID, got, working)
				}
			}
		}
	})
}
