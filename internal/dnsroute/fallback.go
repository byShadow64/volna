package dnsroute

import (
	"context"
	"net/http"
	"net/netip"
	"sync"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

// Route is scoped to one category. Only automatic selection can nominate a
// backup, and only after it resolved both samples. A manual choice is strict.
type Route struct {
	Primary string
	Backup  string
}

func (r Route) valid() bool {
	return providers[r.Primary] != "" && (r.Backup == "" || r.Primary != r.Backup && Automatic(r.Primary) && Automatic(r.Backup))
}

func (r Route) Lookup(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
	return r.lookup(ctx, client, host)
}

func (r Route) exchange(ctx context.Context, c *http.Client, q dns.Message) (dns.Message, error) {
	return r.exchangeWithLimit(ctx, c, q, slots)
}

func (r Route) exchangeWithLimit(ctx context.Context, c *http.Client, q dns.Message, pool chan struct{}) (dns.Message, error) {
	if !r.valid() {
		return dns.Message{}, errProvider
	}
	if len(q.Questions) != 1 || !addressType(q.Questions[0].Type) {
		return dns.Message{}, errQuery
	}
	packet := dns.Message{Header: dns.Header{RecursionDesired: true}, Questions: q.Questions}
	wire, err := packet.Pack()
	if err != nil {
		return dns.Message{}, errQuery
	}
	// Queue time counts toward the overall deadline. Start the primary's
	// timer only once we can actually send a request.
	// Keep this slot until both attempts finish. A retry never queues twice.
	ctx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	select {
	case pool <- struct{}{}:
		defer func() { <-pool }()
	case <-ctx.Done():
		return dns.Message{}, ctx.Err()
	}
	if r.Backup == "" {
		return postDNS(ctx, c, r.Primary, q, wire)
	}
	return r.exchangePair(ctx, c, q, wire, pool)
}

// A primary can still succeed after the backup starts, especially when both
// providers share a slow network. Allow that overlap only within the existing
// deadline and concurrency limit. The question and wire data are read-only.
func (r Route) exchangePair(ctx context.Context, c *http.Client, q dns.Message, wire []byte, pool chan struct{}) (dns.Message, error) {
	type outcome struct {
		reply  dns.Message
		err    error
		backup bool
	}
	pending, stop := context.WithCancel(ctx)
	results := make(chan outcome, 2)
	var workers sync.WaitGroup
	defer func() {
		stop()
		workers.Wait()
	}()
	start := func(provider string) {
		workers.Go(func() {
			reply, err := postDNS(pending, c, provider, q, wire)
			results <- outcome{reply, err, provider == r.Backup}
		})
	}

	deadline, _ := ctx.Deadline()
	delay := time.NewTimer(min(time.Second, time.Until(deadline)/2))
	defer delay.Stop()
	start(r.Primary)
	var backup outcome
	parallel := false
	for remaining := 1; remaining > 0; {
		select {
		case <-delay.C:
			// A busy scheduler may make both cases ready. If the primary
			// result is already queued, inspect it before sharing the name.
			if len(results) == 0 {
				select {
				case pool <- struct{}{}:
					parallel = true
					remaining++
					start(r.Backup)
				default:
					// Under saturation, cancel the primary and reuse its slot
					// as soon as it returns. Never queue a second time.
					stop()
				}
			}
		case got := <-results:
			remaining--
			if remaining > 0 {
				// Return the spare permit as soon as either request finishes.
				// The outstanding one is covered by the original permit.
				<-pool
			}
			if err := ctx.Err(); err != nil {
				return dns.Message{}, err
			}
			// Respect negative answers such as NXDOMAIN and NODATA.
			// Only SERVFAIL or a missing/invalid reply can justify a retry.
			if got.err == nil && got.reply.RCode != dns.RCodeServerFailure {
				return got.reply, nil
			}
			if !parallel {
				return postDNS(ctx, c, r.Backup, q, wire)
			}
			if got.backup {
				backup = got
			}
		}
	}
	// Both failed. Keep the same error semantics as serial failover.
	return backup.reply, backup.err
}
