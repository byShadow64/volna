package resolver

import (
	"context"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// A connection on the old network is still waiting for TCP while a second
// request gets an immediate refusal and refreshes the same cached hostname.
func TestPendingDialFollowsFreshAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const host = "discord.com"
		old := netip.MustParseAddr("8.8.8.8")
		fresh := netip.MustParseAddr("1.1.1.1")
		var lookups, oldDials, freshDials atomic.Int32
		r := withoutProxy()
		r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
			if lookups.Add(1) == 1 {
				return []netip.Addr{old}, time.Minute, nil
			}
			time.Sleep(30 * time.Millisecond)
			return []netip.Addr{netip.MustParseAddr("127.0.0.1"), old, fresh}, time.Minute, nil
		}
		r.dial = func(ctx context.Context, _, addr string) (net.Conn, error) {
			switch addr {
			case "8.8.8.8:443":
				if oldDials.Add(1) == 1 {
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-time.After(1500 * time.Millisecond):
					}
				}
			case "1.1.1.1:443":
				freshDials.Add(1)
				time.Sleep(20 * time.Millisecond)
				return connectedPipe()
			default:
				t.Errorf("unexpected address %q", addr)
			}
			return nil, errDial
		}
		dial := func() error {
			c, err := r.Dial(t.Context(), host)
			if c != nil {
				c.Close()
			}
			return err
		}
		if _, _, err := r.resolve(t.Context(), host, nil); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		result := make(chan error, 1)
		go func() { result <- dial() }()
		synctest.Wait()
		time.Sleep(100 * time.Millisecond)
		if err := dial(); err != nil {
			t.Fatal(err)
		}
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		elapsed := time.Since(start)
		t.Logf("simulated network change: first connection completed after %s, lookups %d, old/new dials %d/%d", elapsed, lookups.Load(), oldDials.Load(), freshDials.Load())
		if elapsed != 150*time.Millisecond || lookups.Load() != 2 || oldDials.Load() != 2 || freshDials.Load() != 2 || len(r.slots) != 0 {
			t.Fatalf("slow recovery, duplicate lookup, invalid dial count or leaked slots (%d)", len(r.slots))
		}
	})
}

// Refreshing another host, an invalid reply, a zero TTL or an unchanged
// answer must not start another TCP attempt, or cut off the original one.
func TestPendingDialRejectsUnusableUpdates(t *testing.T) {
	for _, tc := range []struct {
		name, host, ip string
		ttl            time.Duration
		wantErr        error
	}{
		{"other hostname", "youtube.com", "1.1.1.1", time.Minute, nil},
		{"private address", "discord.com", "192.168.1.1", time.Minute, errDNS},
		{"zero lifetime", "discord.com", "1.1.1.1", 0, nil},
		{"same address", "discord.com", "8.8.8.8", time.Minute, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := withoutProxy()
				var lookups, attempts atomic.Int32
				r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
					if lookups.Add(1) == 1 {
						return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, 50 * time.Millisecond, nil
					}
					return []netip.Addr{netip.MustParseAddr(tc.ip)}, tc.ttl, nil
				}
				r.dial = func(ctx context.Context, _, addr string) (net.Conn, error) {
					attempts.Add(1)
					<-ctx.Done()
					return nil, ctx.Err()
				}
				ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
				defer cancel()
				done := make(chan error, 1)
				go func() { _, err := r.Dial(ctx, "discord.com"); done <- err }()
				time.Sleep(100 * time.Millisecond)
				if _, _, err := r.resolve(t.Context(), tc.host, nil); err != tc.wantErr {
					t.Fatal(err)
				}
				if err := <-done; err != context.DeadlineExceeded {
					t.Fatal(err)
				}
				synctest.Wait()
				if attempts.Load() != 1 || lookups.Load() != 2 || len(r.slots) != 0 {
					t.Fatalf("lookups %d, attempts %d, remaining slots %d", lookups.Load(), attempts.Load(), len(r.slots))
				}
			})
		})
	}
}

func TestPendingDialKeepsLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const host = "discord.com"
		r := withoutProxy()
		var lookups atomic.Int32
		r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
			var ips []netip.Addr
			switch lookups.Add(1) {
			case 1:
				ips = []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("8.8.4.4")}
			case 2:
				ips = []netip.Addr{netip.MustParseAddr("8.8.4.4"), netip.MustParseAddr("1.1.1.1")}
			default:
				ips = []netip.Addr{netip.MustParseAddr("9.9.9.9")}
			}
			return ips, 100 * time.Millisecond, nil
		}
		attempts := make(chan string, 8)
		r.dial = func(ctx context.Context, _, addr string) (net.Conn, error) {
			attempts <- addr
			if addr == "8.8.8.8:443" {
				time.Sleep(250 * time.Millisecond)
				return nil, errDial
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { _, err := r.Dial(ctx, host); done <- err }()
		time.Sleep(200 * time.Millisecond)
		if _, _, err := r.resolve(t.Context(), host, nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(attempts) != 2 || len(r.slots) != 2 {
			t.Fatal("exceeded two concurrent attempts")
		}
		time.Sleep(120 * time.Millisecond)
		if _, _, err := r.resolve(t.Context(), host, nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(attempts) != 3 || <-attempts != "8.8.8.8:443" || <-attempts != "8.8.4.4:443" || <-attempts != "1.1.1.1:443" {
			t.Fatal("retried a previous address or followed more than one replacement")
		}
		cancel()
		if err := <-done; err != context.Canceled {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(r.slots) != 0 || lookups.Load() != 3 {
			t.Fatal("leaked attempts or extra DNS requests")
		}
	})
}

func TestPendingDialIgnoresReorderedAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const host = "discord.com"
		a, b := netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("8.8.4.4")
		r := withoutProxy()
		var lookups, attempts atomic.Int32
		r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
			if lookups.Add(1) == 1 {
				return []netip.Addr{a, b}, 50 * time.Millisecond, nil
			}
			return []netip.Addr{b, a}, time.Minute, nil
		}
		r.dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
			attempts.Add(1)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(110 * time.Millisecond):
				return connectedPipe()
			}
		}
		done := make(chan error, 1)
		go func() {
			c, err := r.Dial(t.Context(), host)
			if c != nil {
				c.Close()
			}
			done <- err
		}()
		time.Sleep(75 * time.Millisecond)
		if _, _, err := r.resolve(t.Context(), host, nil); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil || attempts.Load() != 1 {
			t.Fatalf("reordering by itself caused an extra dial: attempts=%d err=%v", attempts.Load(), err)
		}
	})
}

// A busy session leaves either zero or one dial slot available. A different
// tab refreshes the hostname while the remaining candidates are still queued.
// Keep a started TCP connection alive, but never start a removed address.
func TestPendingDialRefreshesQueuedCandidates(t *testing.T) {
	for _, live := range []bool{false, true} {
		name := "both queued"
		if live {
			name = "one in progress"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const host = "discord.com"
				r := withoutProxy()
				occupied := cap(r.slots)
				if live {
					occupied--
				}
				for range occupied {
					r.slots <- struct{}{}
				}
				var lookups atomic.Int32
				r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
					if lookups.Add(1) == 1 {
						return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("8.8.4.4")}, 150 * time.Millisecond, nil
					}
					return []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("1.1.1.1")}, time.Minute, nil
				}
				var obsolete, fresh, started atomic.Int32
				r.dial = func(ctx context.Context, _, addr string) (net.Conn, error) {
					if live && addr == "8.8.8.8:443" {
						started.Add(1)
						select {
						case <-ctx.Done():
							t.Error("canceled the TCP attempt already in progress")
							return nil, ctx.Err()
						case <-time.After(275 * time.Millisecond):
							return connectedPipe()
						}
					}
					if addr == "1.1.1.1:443" {
						fresh.Add(1)
						select {
						case <-ctx.Done():
							return nil, ctx.Err()
						case <-time.After(35 * time.Millisecond):
							return connectedPipe()
						}
					}
					obsolete.Add(1)
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-time.After(1500 * time.Millisecond):
						return nil, errDial
					}
				}
				start := time.Now()
				result := make(chan error, 1)
				go func() {
					c, err := r.Dial(t.Context(), host)
					if c != nil {
						c.Close()
					}
					result <- err
				}()
				time.Sleep(200 * time.Millisecond)
				if _, _, err := r.resolve(t.Context(), host, nil); err != nil {
					t.Fatal(err)
				}
				time.Sleep(50 * time.Millisecond)
				for range occupied {
					<-r.slots
				}
				if err := <-result; err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				elapsed := time.Since(start)
				t.Logf("simulated DNS change at 200ms, capacity at 250ms: connected at %s, obsolete dials %d", elapsed, obsolete.Load())
				want := 285 * time.Millisecond
				if live {
					want = 275 * time.Millisecond
				}
				if elapsed != want || obsolete.Load() != 0 || fresh.Load() != 1 || (started.Load() == 1) != live || lookups.Load() != 2 || len(r.slots) != 0 {
					t.Fatal("late connection, wrong address or leaked slots")
				}
			})
		})
	}
}

// When a slot is already free and the notification was posted before race,
// selecting the ready slot first must not send TCP to the superseded answer.
func TestPendingDialStartsWithReplacement(t *testing.T) {
	r := withoutProxy()
	host := "discord.com"
	old := netip.MustParseAddr("8.8.8.8")
	current := netip.MustParseAddr("1.1.1.1")
	signal := make(chan struct{})
	close(signal)
	stale := entry{ips: []netip.Addr{old}, replaced: signal}
	r.cache[host] = entry{ips: []netip.Addr{current}, expires: time.Now().Add(time.Minute)}
	r.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
		if addr != "1.1.1.1:443" {
			t.Errorf("stale address %s", addr)
		}
		return connectedPipe()
	}
	for range 32 {
		c, err := r.race(t.Context(), host, stale, false)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		if len(r.slots) != 0 {
			t.Fatal("leaked a slot while following a replacement")
		}
	}
}
