//go:build go1.25

package resolver

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Use virtual time and local pipes, so no external traffic or scheduler jitter
// enters the measurements. The first IPv4 address drops SYNs, the other replies.
func TestSameFamilyFallbackAndExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := withoutProxy()
		var lookups, timeouts atomic.Int32
		r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
			lookups.Add(1)
			return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("8.8.4.4")}, 10 * time.Second, nil
		}
		r.dial = func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr == "8.8.8.8:443" {
				timeouts.Add(1)
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(1500 * time.Millisecond):
					return nil, errDial
				}
			}
			time.Sleep(35 * time.Millisecond)
			c, peer := net.Pipe()
			peer.Close()
			return c, nil
		}
		connect := func() time.Duration {
			t.Helper()
			start := time.Now()
			c, err := r.Dial(t.Context(), "discord.com")
			if err != nil {
				t.Fatal(err)
			}
			c.Close()
			synctest.Wait()
			if len(r.slots) != 0 {
				t.Fatal("unfinished connection attempt")
			}
			return time.Since(start)
		}
		first, repeat := connect(), connect()
		time.Sleep(10 * time.Second)
		refreshed := connect()
		t.Logf("simulated TCP setup with 1.5 s timeout and 35 ms healthy address: first %s, repeat %s, after TTL %s", first, repeat, refreshed)
		if first != 210*time.Millisecond || repeat != 35*time.Millisecond || refreshed != first || lookups.Load() != 2 || timeouts.Load() != 2 {
			t.Fatalf("lookups %d, unreachable dials %d", lookups.Load(), timeouts.Load())
		}
	})
}

func TestBoundedRaceAndCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := withoutProxy()
		r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
			return []netip.Addr{
				netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("8.8.4.4"),
				netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("2606:4700:4700::1111"),
			}, time.Minute, nil
		}
		calls := make(chan string, 4)
		r.dial = func(ctx context.Context, _, addr string) (net.Conn, error) {
			calls <- addr
			<-ctx.Done()
			return nil, ctx.Err()
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err := r.Dial(ctx, "discord.com")
		synctest.Wait()
		if !errors.Is(err, context.DeadlineExceeded) || len(r.slots) != 0 {
			t.Fatal("cancellation", err, len(r.slots))
		}
		if len(calls) != 2 || <-calls != "8.8.8.8:443" || <-calls != "[2606:4700:4700::1111]:443" {
			t.Fatal("expected one attempt per family")
		}
	})
}

func TestImmediateRefusalSkipsStagger(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := withoutProxy()
		r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
			return []netip.Addr{
				netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("8.8.4.4"),
				netip.MustParseAddr("2606:4700:4700::1111"),
			}, time.Minute, nil
		}
		var calls atomic.Int32
		r.dial = func(context.Context, string, string) (net.Conn, error) {
			calls.Add(1)
			return nil, errDial
		}
		start := time.Now()
		_, err := r.Dial(t.Context(), "discord.com")
		if !errors.Is(err, errDial) || calls.Load() != 3 || time.Since(start) != 0 {
			t.Fatalf("err %v, attempts %d, elapsed %s", err, calls.Load(), time.Since(start))
		}
	})
}

func TestSecurePartialAnswerExpiresOnProviderTTL(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A stalled family gives a partial answer with a short TTL. The next
		// complete answer can carry an even shorter TTL from an alias.
		v4 := netip.MustParseAddr("8.8.8.8")
		v6 := netip.MustParseAddr("2606:4700:4700::1111")
		var calls atomic.Int32
		r := WithLookup(func(context.Context, string) ([]netip.Addr, time.Duration, error) {
			if calls.Add(1) == 1 {
				return []netip.Addr{v4}, 5 * time.Second, nil
			}
			return []netip.Addr{v4, v6}, time.Second, nil
		})
		check := func(wantCalls int32, wantIPs int) {
			t.Helper()
			answer, _, err := r.resolve(t.Context(), "discord.com", nil)
			ips := answer.ips
			if err != nil || len(ips) != wantIPs || calls.Load() != wantCalls {
				t.Fatalf("addresses %v, error %v, lookups %d, want %d", ips, err, calls.Load(), wantCalls)
			}
		}
		check(1, 1)
		time.Sleep(5*time.Second - time.Millisecond)
		check(1, 1)
		time.Sleep(time.Millisecond)
		check(2, 2)
		time.Sleep(time.Second)
		check(3, 2)
	})
}

func TestRefreshCooldownAndExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := withoutProxy()
		var lookups, attempts atomic.Int32
		r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
			ttl := time.Minute
			if lookups.Add(1) == 3 {
				ttl = time.Second
			}
			return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, ttl, nil
		}
		r.dial = func(context.Context, string, string) (net.Conn, error) {
			attempts.Add(1)
			return nil, errDial
		}
		check := func(want int32) {
			t.Helper()
			before := attempts.Load()
			_, err := r.Dial(t.Context(), "discord.com")
			if err != errDial || lookups.Load() != want || attempts.Load() != before+1 {
				t.Fatalf("err %v, queries %d, attempts this call %d", err, lookups.Load(), attempts.Load()-before)
			}
		}
		check(1) // No extra DNS or TCP retry on a cold lookup.
		for range 10 {
			check(2) // One early refresh even when the answer is unchanged.
		}
		time.Sleep(5 * time.Second)
		check(3)
		time.Sleep(time.Second)
		check(4) // The shorter DNS TTL always wins over the cooldown.
	})
}

func TestConcurrentRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := withoutProxy()
		const host = "discord.com"
		r.cache[host] = entry{ips: []netip.Addr{netip.MustParseAddr("8.8.8.8")}, expires: time.Now().Add(time.Minute)}
		var queries atomic.Int32
		releaseDial, releaseLookup := make(chan struct{}), make(chan struct{})
		r.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
			if addr == "8.8.8.8:443" {
				<-releaseDial
				return nil, errDial
			}
			return connectedPipe()
		}
		r.lookup = func(ctx context.Context, _ string) ([]netip.Addr, time.Duration, error) {
			queries.Add(1)
			select {
			case <-ctx.Done():
				return nil, 0, ctx.Err()
			case <-releaseLookup:
				return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, time.Minute, nil
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		dial := func(ctx context.Context) error {
			conn, err := r.Dial(ctx, host)
			if conn != nil {
				conn.Close()
			}
			return err
		}
		a, b := make(chan error, 1), make(chan error, 1)
		go func() { a <- dial(ctx) }()
		go func() { b <- dial(t.Context()) }()
		synctest.Wait()
		close(releaseDial)
		synctest.Wait()
		cancel()
		if err := <-a; err != context.Canceled {
			t.Fatal("canceled refresh", err)
		}
		close(releaseLookup)
		if err := <-b; err != nil || queries.Load() != 1 {
			t.Fatal("shared refresh", err, queries.Load())
		}
	})
}

func TestRefreshKeepsCallerDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := withoutProxy()
		const host = "discord.com"
		r.cache[host] = entry{ips: []netip.Addr{netip.MustParseAddr("8.8.8.8")}, expires: time.Now().Add(time.Minute)}
		r.dial = func(context.Context, string, string) (net.Conn, error) {
			time.Sleep(700 * time.Millisecond)
			return nil, errDial
		}
		stopped := make(chan struct{})
		r.lookup = func(ctx context.Context, _ string) ([]netip.Addr, time.Duration, error) {
			<-ctx.Done()
			close(stopped)
			return nil, 0, ctx.Err()
		}
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err := r.Dial(ctx, host)
		<-stopped
		if err != context.DeadlineExceeded || time.Since(start) != time.Second {
			t.Fatalf("err %v, elapsed %s", err, time.Since(start))
		}
	})
}
