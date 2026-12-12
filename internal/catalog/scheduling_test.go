//go:build go1.25

package catalog

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestParallelSampleTimeouts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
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
		t.Logf("simulated DNS selection with two unresponsive providers: %s", time.Since(start))
		if err != nil || plan["ai"] != (Result{Provider: "cloudflare", Passed: 2, Total: 2, Ms: 45}) || calls.Load() != 6 || time.Since(start) != lookupTimeout {
			t.Fatalf("plan %v, error %v, calls %d", plan, err, calls.Load())
		}
	})
}
