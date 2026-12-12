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
	return providers[r.Primary] != "" && (r.Backup == "" || r.Primary != r.Backup && providers[r.Backup] != "")
}

func (r Route) Lookup(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
	return r.lookup(ctx, client, host)
}

func (r Route) exchange(ctx context.Context, c *http.Client, q dns.Message) (dns.Message, error) {
	if !r.valid() {
		return dns.Message{}, errProvider
	}
	if r.Backup == "" {
		return exchange(ctx, c, r.Primary, q)
	}
	ctx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	// Reserve part of the existing budget for a single alternate request.
	first, stop := context.WithTimeout(ctx, min(time.Second, time.Until(deadline)/2))
	reply, err := exchange(first, c, r.Primary, q)
	stop()
	if ctx.Err() != nil {
		return dns.Message{}, ctx.Err()
	}
	// Respect negative answers (including NXDOMAIN and NODATA). A temporary
	// SERVFAIL or a missing/invalid response can be retried on the backup.
	if err == errQuery || err == nil && reply.RCode != dns.RCodeServerFailure {
		return reply, err
	}
	return exchange(ctx, c, r.Backup, q)
}
