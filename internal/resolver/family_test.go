package resolver

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestFixedFamilyOnlyDialsValidatedIPs(t *testing.T) {
	for _, tc := range []struct {
		network, address string
	}{
		{"tcp4", "8.8.8.8:443"},
		{"tcp6", "[2606:4700:4700::1111]:443"},
	} {
		t.Run(tc.network, func(t *testing.T) {
			r := WithFamily(tc.network == "tcp6")
			r.proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
			var lookups, calls atomic.Int32
			r.lookup = func(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
				lookups.Add(1)
				if host != "chatgpt.com" || r.secure {
					t.Error("unexpected DNS mode", host, r.secure)
				}
				return []netip.Addr{
					netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("::1"),
					netip.MustParseAddr("::ffff:8.8.8.8"), netip.MustParseAddr("2606:4700:4700::1111"),
				}, time.Minute, nil
			}
			r.dial = func(_ context.Context, network, addr string) (net.Conn, error) {
				calls.Add(1)
				if network != tc.network || addr != tc.address {
					t.Error("wrong endpoint", network, addr)
				}
				a, b := net.Pipe()
				b.Close()
				return a, nil
			}
			for range 2 {
				c, err := r.Dial(t.Context(), "ChatGPT.COM")
				if err != nil {
					t.Fatal(err)
				}
				c.Close()
			}
			if calls.Load() != 2 || lookups.Load() != 1 {
				t.Fatal(calls.Load(), lookups.Load())
			}
		})
	}
}

func TestFixedFamilyNoFallback(t *testing.T) {
	for _, v6 := range []bool{false, true} {
		r := WithFamily(v6)
		var lookups atomic.Int32
		r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
			lookups.Add(1)
			address := "2606:4700:4700::1111"
			if v6 {
				address = "::ffff:8.8.8.8"
			}
			return []netip.Addr{netip.MustParseAddr(address)}, time.Minute, nil
		}
		r.dial = func(context.Context, string, string) (net.Conn, error) {
			t.Error("out-of-family or proxy dial")
			return nil, errDial
		}
		r.proxy = func(*http.Request) (*url.URL, error) { return &url.URL{Scheme: "http", Host: "example.com"}, nil }
		if _, err := r.Dial(t.Context(), "claude.ai"); !errors.Is(err, errProxy) || lookups.Load() != 0 {
			t.Fatal("configured proxy was bypassed", err, lookups.Load())
		}
		r.proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
		if _, err := r.Dial(t.Context(), "claude.ai"); !errors.Is(err, errDNS) || lookups.Load() != 1 {
			t.Fatal("unexpected fallback", err, lookups.Load())
		}
	}
}
