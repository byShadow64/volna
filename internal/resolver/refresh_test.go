package resolver

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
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
