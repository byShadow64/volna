package resolver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestDialShortBudgetFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := withoutProxy()
		r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
			return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("1.1.1.1")}, time.Minute, nil
		}
		r.dial = func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr == "8.8.8.8:443" {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			time.Sleep(20 * time.Millisecond)
			return connectedPipe()
		}
		ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
		defer cancel()
		start := time.Now()
		c, err := r.Dial(ctx, "example.org")
		if c != nil {
			c.Close()
		}
		synctest.Wait()
		t.Logf("simulated 150 ms budget: TCP result %v after %v", err, time.Since(start))
		if err != nil || c == nil || time.Since(start) != 95*time.Millisecond || len(r.slots) != 0 {
			t.Fatal("late fallback or leaked attempt")
		}
	})
}

func TestCacheProtectsHotHost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const hot = "hot.example.org"
		r := withoutProxy()
		var hotQueries atomic.Int32
		r.lookup = func(_ context.Context, host string) ([]netip.Addr, time.Duration, error) {
			if host == hot {
				hotQueries.Add(1)
				time.Sleep(30 * time.Millisecond)
			}
			return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, time.Minute, nil
		}
		get := func(host string) {
			t.Helper()
			if _, _, err := r.resolve(t.Context(), host, nil); err != nil {
				t.Fatal(err)
			}
		}
		start := time.Now()
		get(hot)
		for i := range 4 * maxCache {
			get(fmt.Sprintf("host%d.example.org", i))
			get(hot)
		}
		t.Logf("simulated DNS cache churn: %d lookups of active host, %v", hotQueries.Load(), time.Since(start))
		if hotQueries.Load() != 1 || len(r.cache) != maxCache {
			t.Fatal("active record evicted by cold names")
		}
		time.Sleep(time.Minute)
		get(hot)
		if hotQueries.Load() != 2 {
			t.Fatal("cache hit extended TTL")
		}
	})
}

func TestCanceledLookupStillConsumesCapacityUntilExit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := withoutProxy()
		var calls atomic.Int32
		release := make(chan struct{})
		r.lookup = func(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
			calls.Add(1)
			<-release
			return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, time.Minute, nil
		}
		for range maxLookups {
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() { _, _, err := r.resolve(ctx, "example.org", nil); done <- err }()
			synctest.Wait()
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, _, err := r.resolve(ctx, "example.org", nil)
		close(release)
		synctest.Wait()
		if !errors.Is(err, errDNS) || calls.Load() != maxLookups || len(r.cache) != 0 || len(r.flights) != 0 {
			t.Fatal("unbounded canceled queries", err, calls.Load(), len(r.cache), len(r.flights))
		}
		if _, _, err := r.resolve(t.Context(), "example.org", nil); err != nil || calls.Load() != maxLookups+1 {
			t.Fatal("capacity not returned", err)
		}
	})
}

func TestCacheDropsExpiredRecordFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const expired = "expired.example.org"
		r := withoutProxy()
		r.lookup = func(_ context.Context, host string) ([]netip.Addr, time.Duration, error) {
			ttl := time.Minute
			if host == expired {
				ttl = time.Second
			}
			return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, ttl, nil
		}
		get := func(host string) {
			t.Helper()
			if _, _, err := r.resolve(t.Context(), host, nil); err != nil {
				t.Fatal(err)
			}
		}
		for i := range maxCache - 1 {
			get(fmt.Sprintf("host%d.example.org", i))
		}
		get(expired)
		time.Sleep(time.Second)
		get("new.example.org")
		if _, retained := r.cache[expired]; retained || len(r.cache) != maxCache {
			t.Fatal("expired answer displaced a live record")
		}
	})
}
