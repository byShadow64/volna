package probe

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestLargeSelectionPrioritizesSlowEndpointsWithinOneTune(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := []string{"youtube", "discord", "ai", "telegram", "github", "gitlab", "npm", "pypi", "cursor", "copilot", "steam", "epic", "gog"}
		ctx := WithSymptoms(t.Context(), map[string]string{"youtube": "auto"})
		targets := selectedTargets(ctx, services)
		if len(targets) != 20 {
			t.Fatalf("unexpected test size: %d", len(targets))
		}
		last := targets[len(targets)-1].host
		other := targets[9].host
		slow := last
		var count, running atomic.Int32
		client := roundTrip(func(req *http.Request) (*http.Response, error) {
			if running.Add(1) > concurrency {
				t.Error("exceeded request limit")
			}
			defer running.Add(-1)
			count.Add(1)
			d := 800 * time.Millisecond
			if req.URL.Host == slow {
				d = 2600 * time.Millisecond
			}
			time.Sleep(d)
			return nil, context.DeadlineExceeded
		})
		check := func(c context.Context, expected time.Duration) {
			t.Helper()
			count.Store(0)
			start := time.Now()
			report := run(c, services, 3, client)
			if elapsed := time.Since(start); elapsed != expected || count.Load() != 60 || running.Load() != 0 || report.Total != 20 {
				t.Fatalf("elapsed=%v, expected=%v, requests=%d, outstanding=%d, report=%d", elapsed, expected, count.Load(), running.Load(), report.Total)
			}
			for i, row := range report.Results {
				if row.Host != targets[i].host || row.Attempts != 3 || row.Problem != "timeout" {
					t.Fatalf("invalid result %d: %+v", i, row)
				}
			}
		}
		tune := WithBatchHistory(ctx)
		check(tune, 10200*time.Millisecond)
		check(tune, 7800*time.Millisecond)
		// A cancellation cannot replace evidence with a partial pass.
		interrupted, cancel := context.WithCancel(tune)
		go func() { time.Sleep(time.Second); cancel() }()
		if got := run(interrupted, services, 3, client); got.Total != 0 || running.Load() != 0 {
			t.Fatal("cancelled pass kept workers or results")
		}
		check(tune, 7800*time.Millisecond)
		check(WithBatchHistory(ctx), 10200*time.Millisecond)
		// A different endpoint is slow on the new route. Its faster reply
		// must not erase the first host's earlier delays in this operation.
		slow = other
		check(tune, 10200*time.Millisecond)
		slow = last
		check(tune, 7800*time.Millisecond)
	})
}
