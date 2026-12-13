package dnsroute

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func testTLSConn() net.Conn {
	a, b := net.Pipe()
	b.Close()
	return a
}

func TestTLSPreferenceLatencyAndExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const host = "dns.mullvad.net"
		ips := slices.Clone(bootstrap[host])
		var attempts atomic.Int32
		tr := directTransport(func(ctx context.Context, name string, ip netip.Addr) (net.Conn, error) {
			attempts.Add(1)
			if name != host || !slices.Contains(ips, ip) {
				t.Error("unexpected provider address", name, ip)
			}
			if ip == ips[0] {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return testTLSConn(), nil
		})
		ctx := context.WithValue(t.Context(), requestContextKey{}, t.Context())
		check := func(want time.Duration, count int32) {
			t.Helper()
			start := time.Now()
			conn, err := tr.DialTLSContext(ctx, "tcp", host+":443")
			if err != nil {
				t.Fatal(err)
			}
			conn.Close()
			synctest.Wait()
			elapsed := time.Since(start)
			t.Logf("handshake took %v, attempts %d", elapsed, attempts.Load())
			if elapsed != want || attempts.Load() != count || !slices.Equal(ips, bootstrap[host]) {
				t.Fatal(elapsed, attempts.Load(), bootstrap[host])
			}
		}
		check(175*time.Millisecond, 2)
		check(0, 3)
		time.Sleep(time.Minute)
		check(175*time.Millisecond, 5)
	})
}

func TestTLSPreferenceFailuresAndCancellation(t *testing.T) {
	const host = "dns.google"
	ips := slices.Clone(bootstrap[host])
	h := &tlsHistory{last: make(map[string]tlsWinner)}
	var calls []netip.Addr
	// All errors are immediate. No stalled parallel candidate is needed.
	dial := func(want netip.Addr, cancel bool) error {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		calls = nil
		conn, err := h.connect(ctx, host+":443", func(ctx context.Context, name string, ip netip.Addr) (net.Conn, error) {
			calls = append(calls, ip)
			if ip != want {
				return nil, errDNS
			}
			if cancel {
				stop()
			}
			return testTLSConn(), nil
		})
		if conn != nil {
			conn.Close()
		}
		return err
	}
	if err := dial(ips[2], false); err != nil || !slices.Equal(calls, ips[:3]) {
		t.Fatal(err, calls)
	}
	order := []netip.Addr{ips[2], ips[1], ips[0], ips[3]}
	if err := dial(netip.Addr{}, false); !errors.Is(err, errDNS) || !slices.Equal(calls, order) {
		t.Fatal(err, calls)
	}
	if err := dial(ips[0], true); !errors.Is(err, context.Canceled) || !slices.Equal(h.candidates(host), order) {
		t.Fatal(err, h.candidates(host))
	}
	if err := dial(ips[0], false); err != nil || !slices.Equal(calls, order[:3]) || !slices.Equal(h.candidates(host), ips) {
		t.Fatal(err, calls, h.candidates(host))
	}
}

func TestTLSPreferenceConcurrentProviders(t *testing.T) {
	h := &tlsHistory{last: make(map[string]tlsWinner)}
	var wg sync.WaitGroup
	for host, ips := range bootstrap {
		initial := slices.Clone(ips)
		want := initial[len(initial)-1]
		for range 8 {
			wg.Go(func() {
				conn, err := h.connect(t.Context(), host+":443", func(ctx context.Context, name string, ip netip.Addr) (net.Conn, error) {
					if name != host || !slices.Contains(initial, ip) {
						t.Error("address crossed provider boundary", host, name, ip)
					}
					if ip != want {
						return nil, errDNS
					}
					return testTLSConn(), nil
				})
				if err != nil {
					t.Error(err)
					return
				}
				conn.Close()
				got := h.candidates(host)
				if got[0] != want || !slices.Equal(got[1:], initial[:len(initial)-1]) || !slices.Equal(bootstrap[host], initial) {
					t.Error(host, got)
				}
			})
		}
	}
	wg.Wait()
}
