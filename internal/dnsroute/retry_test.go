//go:build go1.25

package dnsroute

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

func TestQueuedFallback(t *testing.T) {
	r := Route{Primary: "google", Backup: "quad9"}
	for _, tc := range []struct {
		name            string
		stall, cancel   bool
		primary, backup int32
		want            time.Duration
	}{
		{"healthy after queue", false, false, 1, 0, 1200 * time.Millisecond},
		{"split remaining deadline", true, false, 1, 1, 2100 * time.Millisecond},
		{"cancel in queue", false, true, 0, 0, 200 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Saturation outlasts the normal primary deadline. Neither
				// provider has received a request when the slot opens.
				pool := make(chan struct{}, 1)
				pool <- struct{}{}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.cancel {
					go func() { time.Sleep(200 * time.Millisecond); cancel() }()
				} else {
					go func() { time.Sleep(1200 * time.Millisecond); <-pool }()
				}
				first := mock(t, providers[r.Primary], nil).Transport
				if tc.stall {
					first = roundTrip(hangUntilCanceled)
				}
				c := fallbackClient(t, first, mock(t, providers[r.Backup], nil).Transport, tc.primary, tc.backup)
				start := time.Now()
				reply, err := r.exchangeWithLimit(ctx, c, question("discord.com", dns.TypeA), pool)
				if time.Since(start) != tc.want || tc.cancel && !errors.Is(err, context.Canceled) ||
					!tc.cancel && (err != nil || len(reply.Answers) != 2 || len(pool) != 0) {
					t.Fatal(time.Since(start), reply, err)
				}
			})
		})
	}
}

func TestFallbackKeepsAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pool := make(chan struct{}, 1)
		r := Route{Primary: "google", Backup: "quad9"}
		c := fallbackClient(t, roundTrip(hangUntilCanceled), mock(t, providers[r.Backup], nil).Transport, 1, 1)
		slow := mock(t, providers["google"], func(*dns.Message) { time.Sleep(time.Second) })
		start := time.Now()
		var workers sync.WaitGroup
		workers.Go(func() {
			// A second request is waiting for the same slot when the primary
			// times out. It must not delay the first request's backup.
			time.Sleep(500 * time.Millisecond)
			if _, err := (Route{Primary: "google"}).exchangeWithLimit(t.Context(), slow, question("youtube.com", dns.TypeA), pool); err != nil {
				t.Error(err)
			}
		})
		reply, err := r.exchangeWithLimit(t.Context(), c, question("discord.com", dns.TypeA), pool)
		if err != nil || len(reply.Answers) != 2 || time.Since(start) != time.Second {
			t.Error("backup queued behind another request", reply, err, time.Since(start))
		}
		workers.Wait()
	})
}

func TestRetransmitDuringFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := Route{Primary: "google", Backup: "quad9"}
		backup := mock(t, providers[r.Backup], func(m *dns.Message) {
			time.Sleep(40 * time.Millisecond)
			for range 38 {
				m.Answers = append(m.Answers, m.Answers[1])
			}
		})
		c := fallbackClient(t, roundTrip(hangUntilCanceled), backup.Transport, 1, 1)
		s := Server{ctx: t.Context(), client: c, selectRoute: func(string) Route { return r }}
		queries := []dns.Message{question("Discord.COM", dns.TypeA), question("discord.com", dns.TypeA), question("DISCORD.com", dns.TypeA)}
		queries[1].RecursionDesired = false
		queries[2].Additionals = []dns.Resource{{Header: dns.ResourceHeader{Name: dns.MustNewName("."), Class: 1232}, Body: &dns.OPTResource{}}}
		replies := make([][]byte, len(queries))
		start := time.Now()
		var workers sync.WaitGroup
		for i := range queries {
			queries[i].ID += uint16(i)
			packet := wire(t, queries[i])
			workers.Go(func() {
				if i != 0 {
					time.Sleep(time.Second)
				}
				replies[i] = s.answer(packet, i != 0)
			})
		}
		workers.Wait()
		if time.Since(start) != 1040*time.Millisecond {
			t.Fatal("retransmit restarted primary timeout", time.Since(start))
		}
		for i, q := range queries {
			var m dns.Message
			if err := m.Unpack(replies[i]); err != nil || m.ID != q.ID || !slices.Equal(m.Questions, q.Questions) ||
				m.RecursionDesired != q.RecursionDesired || m.Truncated != (i == 1) || len(m.Answers) != []int{40, 0, 40}[i] {
				t.Fatal(i, m, err)
			}
		}
	})
}

func TestConcurrentRouteIsolationAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var manual, recovered atomic.Bool
		first := mock(t, providers["google"], func(m *dns.Message) {
			if !recovered.Load() {
				time.Sleep(100 * time.Millisecond)
				m.RCode, m.Answers = dns.RCodeServerFailure, nil
			}
		})
		c := fallbackClient(t, first.Transport, mock(t, providers["quad9"], nil).Transport, 5, 1)
		s := Server{ctx: t.Context(), client: c, selectRoute: func(string) Route {
			if manual.Load() {
				return Route{Primary: "google"}
			}
			return Route{Primary: "google", Backup: "quad9"}
		}}
		check := func(q dns.Message, expected dns.RCode) {
			var m dns.Message
			if err := m.Unpack(s.answer(wire(t, q), true)); err != nil || m.RCode != expected || !slices.Equal(m.Questions, q.Questions) {
				t.Error("crossed DNS requests", q, m, err)
			}
		}
		q := question("discord.com", dns.TypeA)
		var workers sync.WaitGroup
		workers.Go(func() { check(q, dns.RCodeSuccess) })
		synctest.Wait()
		manual.Store(true)
		for _, query := range []dns.Message{q, q, question("discord.com", dns.TypeAAAA), question("youtube.com", dns.TypeA)} {
			workers.Go(func() { check(query, dns.RCodeServerFailure) })
		}
		workers.Wait()
		recovered.Store(true)
		check(q, dns.RCodeSuccess)
	})
}

func TestCancelSharedFallback(t *testing.T) {
	for _, backupCalls := range []int32{0, 1} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			c := fallbackClient(t, roundTrip(hangUntilCanceled), roundTrip(hangUntilCanceled), 1, backupCalls)
			s := Server{ctx: ctx, client: c, selectRoute: func(string) Route { return Route{Primary: "google", Backup: "quad9"} }}
			packet := wire(t, question("discord.com", dns.TypeA))
			var workers sync.WaitGroup
			for range 16 {
				workers.Go(func() {
					var m dns.Message
					if err := m.Unpack(s.answer(packet, true)); err != nil || m.RCode != dns.RCodeServerFailure {
						t.Error(m, err)
					}
				})
			}
			synctest.Wait()
			if backupCalls != 0 {
				time.Sleep(1100 * time.Millisecond)
			}
			cancel()
			workers.Wait()
			if len(s.pending) != 0 {
				t.Fatal("pending queries survived shutdown")
			}
		})
	}
}
