package resolver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/byShadow64/volna/internal/netguard"
)

const (
	typeA     = 1
	typeCNAME = 5
	typeAAAA  = 28
)

type dnsClient struct{ client *http.Client }

type answer struct {
	ips []netip.Addr
	ttl time.Duration
}

func (d dnsClient) lookup(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	replies := make(chan answer, 2)
	for _, kind := range []int{typeA, typeAAAA} {
		go func() { replies <- query(ctx, d.client, host, kind) }()
	}
	var ips []netip.Addr
	ttl := 2 * time.Minute
	var grace <-chan time.Time
collect:
	for i := range 2 {
		select {
		case a := <-replies:
			if len(a.ips) > 0 {
				ips = append(ips, a.ips...)
				ttl = min(ttl, a.ttl)
			}
			// As in dnsroute.lookup, reserve up to 100 ms of the caller's
			// budget, but only after receiving a usable public address.
			if deadline, ok := ctx.Deadline(); ok && i == 0 && slices.ContainsFunc(ips, netguard.Public) {
				left := time.Until(deadline)
				grace = time.After(left - min(left/20, 100*time.Millisecond))
			}
		case <-grace:
			ttl = min(ttl, 5*time.Second)
			break collect
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		}
	}
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	if len(ips) == 0 {
		return nil, 0, errDNS
	}
	return ips, ttl, nil
}

type record struct {
	Name string
	Type int
	TTL  uint32
	Data string
}

// query uses Google's JSON endpoint. Only answers on the requested CNAME
// chain can supply destination addresses, and aliases constrain the TTL too.
func query(ctx context.Context, client *http.Client, host string, kind int) answer {
	u := "https://dns.google/resolve?name=" + url.QueryEscape(host) + "&type=" + strconv.Itoa(kind)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return answer{}
	}
	req.Header.Set("Accept", "application/dns-json, application/json")
	resp, err := client.Do(req)
	if err != nil {
		return answer{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return answer{}
	}
	const maxBody = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(data) > maxBody {
		return answer{}
	}
	var msg struct {
		Status   *int
		TC       bool
		Question []record
		Answer   []record
	}
	if json.Unmarshal(data, &msg) != nil || msg.Status == nil || *msg.Status != 0 || msg.TC ||
		len(msg.Question) != 1 || msg.Question[0].Type != kind || canonical(msg.Question[0].Name) != host {
		return answer{}
	}
	ttl := 2 * time.Minute
	for range 9 {
		var ips []netip.Addr
		alias := ""
		for _, rec := range msg.Answer {
			if canonical(rec.Name) != host {
				continue
			}
			switch rec.Type {
			case typeCNAME:
				alias = canonical(rec.Data)
				if !netguard.ValidName(alias) {
					return answer{}
				}
			case kind:
				ip, err := netip.ParseAddr(rec.Data)
				if err != nil || ip.Is4() != (kind == typeA) {
					continue
				}
				ips = append(ips, ip)
			default:
				continue
			}
			ttl = min(ttl, time.Duration(rec.TTL)*time.Second)
		}
		if alias == "" {
			return answer{ips, ttl}
		}
		host = alias
	}
	return answer{}
}

func canonical(host string) string { return strings.ToLower(strings.TrimSuffix(host, ".")) }
