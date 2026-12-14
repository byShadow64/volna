package dnsroute

import (
	"context"
	"net/http"
	"net/netip"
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
	// Hold one slot across both attempts so a retry never queues a second time.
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
	deadline, _ := ctx.Deadline()
	// Reserve part of the existing budget for a single alternate request.
	first, stop := context.WithTimeout(ctx, min(time.Second, time.Until(deadline)/2))
	reply, err := postDNS(first, c, r.Primary, q, wire)
	stop()
	if ctx.Err() != nil {
		return dns.Message{}, ctx.Err()
	}
	// Respect negative answers (including NXDOMAIN and NODATA). A temporary
	// SERVFAIL or a missing/invalid response can be retried on the backup.
	if err == nil && reply.RCode != dns.RCodeServerFailure {
		return reply, nil
	}
	return postDNS(ctx, c, r.Backup, q, wire)
}
