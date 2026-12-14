package dnsroute

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

// A provider served a connection on its secondary address. After a network
// change that entire IP family may be unavailable.
func TestTLSFamilyChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const host = "dns.google"
		ips := slices.Clone(bootstrap[host])
		h := tlsHistory{last: map[string]tlsWinner{host: {ips[2], time.Now().Add(time.Minute)}}}
		var attempts atomic.Int32
		start := time.Now()
		c, err := h.connect(t.Context(), host+":443", func(ctx context.Context, _ string, ip netip.Addr) (net.Conn, error) {
			attempts.Add(1)
			if ip.Is4() {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			time.Sleep(25 * time.Millisecond)
			return testTLSConn(), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		synctest.Wait()
		t.Logf("simulated family change: TLS ready after %v, %d attempts", time.Since(start), attempts.Load())
		if time.Since(start) != 200*time.Millisecond || attempts.Load() != 2 || !slices.Equal(ips, bootstrap[host]) {
			t.Fatal("late fallback or modified bootstrap addresses")
		}
		for hst, list := range bootstrap {
			// IPv4-only manual services have no second family to alternate.
			dual := slices.ContainsFunc(list, netip.Addr.Is6)
			for _, winner := range list {
				h.last[hst] = tlsWinner{winner, time.Now().Add(time.Minute)}
				order := h.candidates(hst)
				if order[0] != winner || len(order) != len(list) {
					t.Fatal(hst, order)
				}
				for i, ip := range order {
					if !slices.Contains(list, ip) || slices.Contains(order[:i], ip) || dual && i > 0 && ip.Is4() == order[i-1].Is4() {
						t.Fatal("not a family-alternating permutation", hst, order)
					}
				}
			}
		}
	})
}

func TestTLSLastEndpointWithShortBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const host = "dns.google"
		last := bootstrap[host][3]
		ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
		defer cancel()
		start := time.Now()
		var attempts atomic.Int32
		c, err := dialProvider(ctx, host+":443", func(ctx context.Context, _ string, ip netip.Addr) (net.Conn, error) {
			attempts.Add(1)
			if ip != last {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			time.Sleep(30 * time.Millisecond)
			return testTLSConn(), nil
		})
		if c != nil {
			c.Close()
		}
		synctest.Wait()
		t.Logf("simulated 400 ms budget: TLS result %v after %v, %d attempts", err, time.Since(start), attempts.Load())
		if err != nil || c == nil || attempts.Load() != 4 || time.Since(start) != 330*time.Millisecond {
			t.Fatal("deadline consumed before last endpoint responded")
		}
	})
}

func TestDNSAnswerAgesDuringFamilyWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := mock(t, providers["google"], func(m *dns.Message) {
			if m.Questions[0].Type == dns.TypeAAAA {
				time.Sleep(1400 * time.Millisecond)
			} else {
				m.Answers[0].Header.TTL = 1
			}
		})
		ips, ttl, err := lookup(t.Context(), client, "google", "example.org")
		if err != nil || len(ips) != 2 || ttl != 0 {
			t.Fatal("CNAME expired during wait", ips, ttl, err)
		}
	})
}
