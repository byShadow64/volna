package dnsroute

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

// An observed context lets the test release a saturated set of requests only
// after the additional query has started waiting. No scheduler sleeps needed.
type observedContext struct {
	context.Context
	once    sync.Once
	waiting chan struct{}
}

func (c *observedContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func TestParallelBurst(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	queued := &observedContext{Context: ctx, waiting: make(chan struct{})}
	release := make(chan struct{})
	started := make(chan struct{}, cap(slots)+2)
	var active, peak atomic.Int32
	c := mock(t, providers["google"], nil)
	base := c.Transport
	c.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old; old = peak.Load() {
			if peak.CompareAndSwap(old, n) {
				break
			}
		}
		started <- struct{}{}
		select {
		case <-release:
			return base.RoundTrip(req)
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	})
	q := question("discord.com", dns.TypeA)
	results := make(chan error, cap(slots)+1)
	send := func(ctx context.Context) {
		_, err := exchange(ctx, c, "google", q)
		results <- err
	}
	for range cap(slots) {
		go send(ctx)
	}
	for range cap(slots) {
		select {
		case <-started:
		case err := <-results:
			t.Fatalf("unexpected early failure: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	// A canceled waiter must not consume a slot or issue a request.
	waitCtx, stop := context.WithCancel(ctx)
	suspended := &observedContext{Context: waitCtx, waiting: make(chan struct{})}
	go send(suspended)
	select {
	case <-suspended.waiting:
		stop()
	case err := <-results:
		stop()
		t.Fatalf("saturated queue rejected a new query: %v", err)
	case <-ctx.Done():
		stop()
		t.Fatal(ctx.Err())
	}
	if err := <-results; !errors.Is(err, context.Canceled) {
		t.Fatalf("queued cancellation: %v", err)
	}
	go send(queued)
	select {
	case <-queued.waiting:
	case err := <-results:
		t.Errorf("burst failed before a running request could complete: %v", err)
		close(release)
		for range cap(slots) {
			<-results
		}
		return
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	close(release)
	for range cap(slots) + 1 {
		if err := <-results; err != nil {
			t.Errorf("request failed: %v", err)
		}
	}
	if peak.Load() != int32(cap(slots)) {
		t.Errorf("peak concurrent transactions %d", peak.Load())
	}
}

func TestPartialFamilyErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure dns.Type
		change  func(*dns.Message)
		want    time.Duration
	}{
		{"refused IPv6", dns.TypeAAAA, func(m *dns.Message) { m.RCode = dns.RCodeRefused; m.Answers = nil }, 5 * time.Second},
		{"server error IPv4", dns.TypeA, func(m *dns.Message) { m.RCode = dns.RCodeServerFailure; m.Answers = nil }, 5 * time.Second},
		{"invalid IPv6", dns.TypeAAAA, func(m *dns.Message) { m.Answers[1].Body = &dns.AAAAResource{AAAA: netip.MustParseAddr("::1").As16()} }, 5 * time.Second},
		{"no IPv6 records", dns.TypeAAAA, func(m *dns.Message) { m.Answers = nil }, 13 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := mock(t, providers["cloudflare"], func(m *dns.Message) {
				if m.Questions[0].Type == tc.failure {
					tc.change(m)
				}
			})
			start := time.Now()
			ips, ttl, err := lookup(t.Context(), c, "cloudflare", "discord.com")
			if err != nil || len(ips) != 1 || ips[0].Is4() != (tc.failure == dns.TypeAAAA) || !validLife(start, ttl, tc.want) {
				t.Fatalf("got %v, TTL %v, %v", ips, ttl, err)
			}
		})
	}
}

func TestCanceledBeforeExchange(t *testing.T) {
	var count atomic.Int32
	c := mock(t, providers["quad9"], func(m *dns.Message) { count.Add(1) })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := exchange(ctx, c, "quad9", question("discord.com", dns.TypeA))
	if !errors.Is(err, context.Canceled) || count.Load() != 0 {
		t.Fatal(err, count.Load())
	}
}

func TestServerFailureDoesNotPoisonNextReply(t *testing.T) {
	c := mock(t, providers["quad9"], nil)
	good := c.Transport
	s := Server{ctx: t.Context(), client: c, selectRoute: func(host string) Route { return Route{Primary: "quad9"} }}
	for _, kind := range []dns.Type{dns.TypeA, dns.TypeAAAA} {
		q := question("discord.com", kind)
		for _, failure := range []int{http.StatusBadGateway, http.StatusTooManyRequests, http.StatusOK} {
			c.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
				resp, err := good.RoundTrip(req)
				if err != nil {
					return nil, err
				}
				resp.StatusCode = failure
				// A provider can return an HTML error page with HTTP 200.
				if failure == http.StatusOK {
					resp.Header.Set("Content-Type", "text/html")
				}
				return resp, nil
			})
			for _, want := range []dns.RCode{dns.RCodeServerFailure, dns.RCodeSuccess} {
				q.ID++
				var m dns.Message
				if err := m.Unpack(s.answer(wire(t, q), true)); err != nil || m.ID != q.ID || m.RCode != want || len(m.Questions) != 1 || m.Questions[0].Type != kind {
					t.Fatal(err, m)
				}
				if (want == dns.RCodeSuccess) != (len(m.Answers) > 0) {
					t.Fatal("wrong answer count", len(m.Answers))
				}
				c.Transport = good
			}
		}
	}
}
