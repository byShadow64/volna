package dnsroute

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

// Keep the local transport responsive to cancellation. No provider is
// contacted, and synctest advances simulated time only when all calls block.
func timedDNS(t *testing.T, provider string, ms int, change func(*dns.Message)) http.RoundTripper {
	t.Helper()
	next := mock(t, providers[provider], change).Transport
	return roundTrip(func(req *http.Request) (*http.Response, error) {
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-time.After(time.Duration(ms) * time.Millisecond):
			return next.RoundTrip(req)
		}
	})
}

func TestAutomaticDNSLatePrimary(t *testing.T) {
	r := Route{Primary: "google", Backup: "quad9"}
	// A timely negative answer is final regardless of which provider sent
	// it. An unusable response or SERVFAIL must not cancel the other attempt.
	failure := func(m *dns.Message) { m.RCode = dns.RCodeServerFailure; m.Answers = nil }
	negative := func(m *dns.Message) { m.RCode = dns.RCodeNameError; m.Answers = nil }
	invalid := func(m *dns.Message) { m.Answers[1].Body = &dns.AResource{A: [4]byte{127, 0, 0, 1}} }
	for _, tc := range []struct {
		name            string
		primary, backup int
		first, second   func(*dns.Message)
		want            int
		code            dns.RCode
		wantErr         error
	}{
		{"backup stalls", 1100, 5000, nil, nil, 1100, dns.RCodeSuccess, nil},
		{"backup returns SERVFAIL", 1100, 20, nil, failure, 1100, dns.RCodeSuccess, nil},
		{"invalid backup", 1100, 20, nil, invalid, 1100, dns.RCodeSuccess, nil},
		{"primary returns SERVFAIL", 1100, 140, failure, nil, 1140, dns.RCodeSuccess, nil},
		{"primary rejects name", 1100, 140, negative, nil, 1100, dns.RCodeNameError, nil},
		{"backup rejects name", 1100, 20, nil, negative, 1020, dns.RCodeNameError, nil},
		{"both fail", 1100, 20, failure, failure, 1100, dns.RCodeServerFailure, nil},
		{"backup has no usable address", 1100, 20, failure, invalid, 1100, 0, errDNS},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := fallbackClient(t, timedDNS(t, r.Primary, tc.primary, tc.first), timedDNS(t, r.Backup, tc.backup, tc.second), 1, 1)
				pool := make(chan struct{}, 2)
				start := time.Now()
				query := question("discord.com", dns.TypeA)
				out, err := r.exchangeWithLimit(t.Context(), c, query, pool)
				elapsed := time.Since(start)
				if !errors.Is(err, tc.wantErr) || err == nil && (out.RCode != tc.code || out.ID != query.ID) ||
					elapsed != time.Duration(tc.want)*time.Millisecond || len(pool) != 0 {
					t.Fatalf("elapsed=%v id=%v RCode=%v error=%v slots=%d", elapsed, out.ID, out.RCode, err, len(pool))
				}
			})
		})
	}
}

func TestAutomaticDNSDeadlineAndSlots(t *testing.T) {
	r := Route{Primary: "google", Backup: "quad9"}
	for _, slots := range []int{1, 2} {
		synctest.Test(t, func(t *testing.T) {
			var active, peak atomic.Int32
			pool := make(chan struct{}, slots)
			waiting := roundTrip(func(req *http.Request) (*http.Response, error) {
				n := active.Add(1)
				defer active.Add(-1)
				peak.Store(n)
				if len(pool) < int(n) {
					t.Error("request without admission")
				}
				return hangUntilCanceled(req)
			})
			c := fallbackClient(t, waiting, waiting, 1, 1)
			ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
			defer cancel()
			start := time.Now()
			_, err := r.exchangeWithLimit(ctx, c, question("discord.com", dns.TypeA), pool)
			if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 600*time.Millisecond || len(pool) != 0 || active.Load() != 0 || int(peak.Load()) != slots {
				t.Fatal(time.Since(start), err, len(pool), active.Load(), peak.Load())
			}
		})
	}
}

// A dead endpoint must not reserve an unused slot while the other endpoint
// finishes. A separate manual lookup gets the freed slot immediately.
func TestAutomaticDNSReleasesSpareCapacity(t *testing.T) {
	for _, latePrimary := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			r := Route{Primary: "google", Backup: "quad9"}
			pool := make(chan struct{}, 2)
			failure := func(m *dns.Message) { m.RCode = dns.RCodeServerFailure; m.Answers = nil }
			primary := timedDNS(t, r.Primary, 1100, failure)
			backup := timedDNS(t, r.Backup, 600, nil)
			if latePrimary {
				primary = timedDNS(t, r.Primary, 1600, nil)
				backup = timedDNS(t, r.Backup, 100, failure)
			}
			c := fallbackClient(t, primary, backup, 1, 1)
			q := question("discord.com", dns.TypeA)
			done := make(chan error, 1)
			go func() { _, err := r.exchangeWithLimit(t.Context(), c, q, pool); done <- err }()
			start := time.Now()
			time.Sleep(1200 * time.Millisecond)
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			_, err := (Route{Primary: r.Backup}).exchangeWithLimit(ctx, mock(t, providers[r.Backup], nil), q, pool)
			elapsed := time.Since(start)
			if final := <-done; err != nil || final != nil || elapsed != 1200*time.Millisecond || len(pool) != 0 {
				t.Fatal(err, final, elapsed, len(pool))
			}
		})
	}
}
