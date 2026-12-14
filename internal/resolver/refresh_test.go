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

func connectedPipe() (net.Conn, error) {
	c, peer := net.Pipe()
	peer.Close()
	return c, nil
}

func TestRecoverStaleAddresses(t *testing.T) {
	// A site moves before its DNS TTL has expired. Several old addresses
	// disappear together, and one still appears in the new DNS response.
	old := netip.MustParseAddr("8.8.8.8")
	other := netip.MustParseAddr("8.8.4.4")
	fresh := netip.MustParseAddr("1.1.1.1")
	var queries, first, second, current atomic.Int32
	r := WithLookup(func(_ context.Context, host string) ([]netip.Addr, time.Duration, error) {
		if host != "discord.com" {
			t.Errorf("unexpected lookup %q", host)
		}
		if queries.Add(1) == 1 {
			return []netip.Addr{old, other}, time.Minute, nil
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1"), old, fresh}, time.Minute, nil
	})
	r.proxy = withoutProxy().proxy
	r.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
		switch addr {
		case "8.8.8.8:443":
			if first.Add(1) == 1 {
				return connectedPipe()
			}
		case "8.8.4.4:443":
			second.Add(1)
		case "1.1.1.1:443":
			current.Add(1)
			return connectedPipe()
		default:
			t.Errorf("disallowed destination %s", addr)
		}
		return nil, errDial
	}
	for i := range 3 {
		c, err := r.Dial(t.Context(), "Discord.COM")
		if err != nil {
			t.Fatalf("connection %d failed with %d lookups: %v", i+1, queries.Load(), err)
		}
		c.Close()
	}
	if queries.Load() != 2 || first.Load() != 2 || second.Load() != 1 || current.Load() != 2 {
		t.Fatalf("lookups %d, attempts by address %d/%d/%d", queries.Load(), first.Load(), second.Load(), current.Load())
	}
}

func TestInvalidRefreshRejected(t *testing.T) {
	r := withoutProxy()
	var lookups, attempts atomic.Int32
	r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
		if lookups.Add(1) == 1 {
			return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, time.Minute, nil
		}
		return []netip.Addr{netip.MustParseAddr("::1")}, time.Minute, nil
	}
	r.dial = func(context.Context, string, string) (net.Conn, error) {
		attempts.Add(1)
		return nil, errDial
	}
	if _, err := r.Dial(t.Context(), "youtube.com"); !errors.Is(err, errDial) || lookups.Load() != 1 {
		t.Fatal("cold lookup should not trigger a retry", lookups.Load(), err)
	}
	if _, err := r.Dial(t.Context(), "youtube.com"); !errors.Is(err, errDNS) || lookups.Load() != 2 || attempts.Load() != 2 {
		t.Fatal("private answer", lookups.Load(), attempts.Load(), err)
	}
}

// A transient TCP failure can trigger an early refresh. If the lookup cannot
// start or its last waiter leaves, the original answer is still within TTL.
func TestInterruptedRefreshKeepsOriginalLifetime(t *testing.T) {
	for _, reason := range []string{"overload", "canceled"} {
		t.Run(reason, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const host = "example.org"
				r := withoutProxy()
				var calls, attempts atomic.Int32
				r.lookup = func(ctx context.Context, _ string) ([]netip.Addr, time.Duration, error) {
					if calls.Add(1) == 1 {
						return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, time.Second, nil
					}
					<-ctx.Done()
					return nil, 0, ctx.Err()
				}
				r.dial = func(context.Context, string, string) (net.Conn, error) {
					if attempts.Add(1) == 1 {
						return nil, errDial
					}
					return connectedPipe()
				}
				original, _, err := r.resolve(t.Context(), host, nil)
				if err != nil {
					t.Fatal(err)
				}
				time.Sleep(500 * time.Millisecond)
				wantCalls := int32(1)
				if reason == "overload" {
					r.draining = maxLookups
					if _, err := r.Dial(t.Context(), host); err != errDNS {
						t.Fatalf("refresh under load: %v", err)
					}
				} else {
					wantCalls++
					ctx, cancel := context.WithCancel(t.Context())
					done := make(chan error, 1)
					go func() { _, err := r.Dial(ctx, host); done <- err }()
					synctest.Wait()
					cancel()
					if err := <-done; err != context.Canceled {
						t.Fatalf("abandoned refresh: %v", err)
					}
					synctest.Wait()
				}
				c, err := r.Dial(t.Context(), host)
				if err != nil {
					t.Fatalf("another tab lost the live answer: %v", err)
				}
				c.Close()
				if calls.Load() != wantCalls || attempts.Load() != 2 || r.cache[host].replaced != original.replaced {
					t.Fatal("lost the original answer or its notification channel")
				}
				time.Sleep(500 * time.Millisecond)
				r.draining = maxLookups
				if _, err := r.Dial(t.Context(), host); err != errDNS || attempts.Load() != 2 {
					t.Fatal("the interrupted refresh extended the original TTL")
				}
			})
		})
	}
}

func TestNewWaiterJoinsRefreshWithoutReusingOldAddress(t *testing.T) {
	for _, address := range []string{"1.1.1.1", "127.0.0.1"} {
		t.Run(address, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const host = "example.org"
				r := withoutProxy()
				old := []netip.Addr{netip.MustParseAddr("8.8.8.8")}
				r.cache[host] = entry{ips: old, expires: time.Now().Add(time.Minute)}
				release := make(chan struct{})
				r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
					<-release
					return []netip.Addr{netip.MustParseAddr(address)}, 0, nil
				}
				results := make(chan error, 2)
				resolve := func(failed []netip.Addr) {
					answer, _, err := r.resolve(t.Context(), host, failed)
					if err == nil && (len(answer.ips) != 1 || answer.ips[0].String() != address) {
						t.Error("served the previous address during a refresh")
					}
					results <- err
				}
				go resolve(old)
				synctest.Wait()
				go resolve(nil)
				synctest.Wait()
				if p := r.flights[host]; p == nil || p.waiters != 2 || len(results) != 0 {
					t.Error("new request did not join the refresh")
				}
				close(release)
				var want error
				if address == "127.0.0.1" {
					want = errDNS
				}
				for range 2 {
					if err := <-results; err != want {
						t.Fatalf("unexpected refresh result: %v", err)
					}
				}
				if _, ok := r.cache[host]; ok {
					t.Fatal("invalid or zero-TTL replacement left a cached answer")
				}
			})
		})
	}
}
