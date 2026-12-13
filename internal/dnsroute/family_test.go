//go:build go1.25

package dnsroute

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

// Simulate one stalled HTTPS request while the other family responds.
// This is a local round tripper and a virtual clock, with no network access.
func delayedFamily(t *testing.T, slow dns.Type, delay time.Duration, invalid bool) (*http.Client, <-chan struct{}) {
	stopped := make(chan struct{})
	c := mock(t, providers["quad9"], func(m *dns.Message) {
		if invalid && m.Questions[0].Type == dns.TypeA {
			m.Answers[1].Body = &dns.AResource{A: [4]byte{127, 0, 0, 1}}
		}
	})
	base := c.Transport
	c.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		copy, err := req.GetBody()
		if err != nil {
			t.Error(err)
			return nil, err
		}
		defer copy.Close()
		b, err := io.ReadAll(copy)
		var m dns.Message
		if err != nil || m.Unpack(b) != nil {
			t.Error("invalid test question")
			return nil, errQuery
		}
		if m.Questions[0].Type == slow {
			defer close(stopped)
			select {
			case <-req.Context().Done():
				return nil, req.Context().Err()
			case <-time.After(delay):
			}
		}
		return base.RoundTrip(req)
	})
	return c, stopped
}

func TestHangingFamily(t *testing.T) {
	for _, tc := range []struct {
		stalled dns.Type
		address string
	}{{dns.TypeAAAA, "8.8.8.8"}, {dns.TypeA, "2606:4700:4700::1111"}} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			c, stopped := delayedFamily(t, tc.stalled, time.Minute, false)
			start := time.Now()
			ips, ttl, err := lookup(ctx, c, "quad9", "discord.com")
			t.Logf("stalled %v: addresses %v, elapsed %s, error %v", tc.stalled, ips, time.Since(start), err)
			if err != nil || len(ips) != 1 || ips[0] != netip.MustParseAddr(tc.address) || ttl != 5*time.Second || ctx.Err() != nil {
				t.Fatalf("ips %v, TTL %s, error %v", ips, ttl, err)
			}
			synctest.Wait()
			select {
			case <-stopped:
			default:
				t.Fatal("stalled request was not canceled")
			}
		})
	}
}

func TestLateIPv6AndInvalidIPv4(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		c, _ := delayedFamily(t, dns.TypeAAAA, 1800*time.Millisecond, false)
		ips, ttl, err := lookup(ctx, c, "quad9", "discord.com")
		if err != nil || len(ips) != 2 || ttl != 13*time.Second-1800*time.Millisecond {
			t.Fatal("late IPv6 answer lost", ips, ttl, err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		c, _ := delayedFamily(t, dns.TypeAAAA, time.Minute, true)
		ips, _, err := lookup(ctx, c, "quad9", "discord.com")
		if !errors.Is(err, context.DeadlineExceeded) || len(ips) != 0 {
			t.Fatal("private address accepted", ips, err)
		}
	})
}
