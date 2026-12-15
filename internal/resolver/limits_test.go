package resolver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestPerFamilyAndCacheLimits(t *testing.T) {
	var v4, v6 []netip.Addr
	for i := 1; i <= maxAddresses+1; i++ {
		v4 = append(v4, netip.MustParseAddr(fmt.Sprintf("8.8.8.%d", i)))
		v6 = append(v6, netip.MustParseAddr(fmt.Sprintf("2606:4700:4700::%d", i)))
	}
	if got := publicOnly(slices.Concat(v4, v6)); !slices.Equal(got, slices.Concat(v4[:maxAddresses], v6[:maxAddresses])) {
		t.Fatal(got)
	}
	r := WithLookup(func(context.Context, string) ([]netip.Addr, time.Duration, error) {
		return []netip.Addr{v4[0]}, time.Minute, nil
	})
	for i := range maxCache + 1 {
		host := fmt.Sprintf("%d.example.com", i)
		if _, _, err := r.resolve(t.Context(), host, nil); err != nil {
			t.Fatal(err)
		}
		if len(r.cache) != min(i+1, maxCache) || len(r.cache[host].ips) != 1 {
			t.Fatal(i, len(r.cache))
		}
	}
}

func TestResolverOverloadAndCancellation(t *testing.T) {
	r := withoutProxy()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := r.lookup(ctx, "bad host"); err == nil {
		t.Fatal("system resolver accepted a cancelled, invalid name")
	}
	if _, _, err := r.resolve(ctx, "example.com", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := r.race(ctx, "example.com", entry{}, false); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for i := range maxLookups {
		r.flights[fmt.Sprint(i)] = &pending{}
	}
	if _, _, err := r.resolve(t.Context(), "example.com", nil); !errors.Is(err, errDNS) || len(r.flights) != maxLookups {
		t.Fatal(err, len(r.flights))
	}
}

func TestExpiredReplacementKeepsOriginalDial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		r := withoutProxy()
		const host = "example.org"
		signal := make(chan struct{})
		close(signal)
		r.cache[host] = entry{ips: []netip.Addr{netip.MustParseAddr("1.1.1.1")}, expires: time.Now().Add(-time.Second)}
		r.dial = func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != "8.8.8.8:443" {
				t.Error(addr)
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}
		ans := entry{ips: []netip.Addr{netip.MustParseAddr("8.8.8.8")}, replaced: signal}
		if _, err := r.race(ctx, host, ans, false); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	})
}

func TestQueuedDialUsesCallerDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := withoutProxy()
		r.slots = make(chan struct{})
		r.dial = func(context.Context, string, string) (net.Conn, error) {
			t.Error("attempted TCP without a shared slot")
			return nil, errDial
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		answer := entry{ips: []netip.Addr{netip.MustParseAddr("8.8.8.8")}}
		if _, err := r.race(ctx, "example.org", answer, false); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	})
}
