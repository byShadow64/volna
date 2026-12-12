// Package dnsroute resolves public service names through selected RFC 8484
// providers. The local listener accepts only names enabled by its caller.
package dnsroute

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/byShadow64/volna/internal/netguard"
	dns "golang.org/x/net/dns/dnsmessage"
)

const (
	maxQuery        = 4096
	maxReply        = 16384
	wireType        = "application/dns-message"
	exchangeTimeout = 3 * time.Second
	partialTTL      = 5 // seconds, at most, until we retry a failed address family
)

var (
	providers = map[string]string{
		"google":     "https://dns.google/dns-query",
		"cloudflare": "https://cloudflare-dns.com/dns-query",
		"quad9":      "https://dns.quad9.net/dns-query",
		"adguard":    "https://unfiltered.adguard-dns.com/dns-query",
		"mullvad":    "https://dns.mullvad.net/dns-query",
		"controld":   "https://freedns.controld.com/p0",
		"digiges":    "https://dns.digitale-gesellschaft.ch/dns-query",
		"libredns":   "https://doh.libredns.gr/dns-query",
		"uncensored": "https://anycast.uncensoreddns.org/dns-query",
	}
	errDNS      = errors.New("не удалось получить корректный ответ DNS")
	errQuery    = errors.New("недопустимый запрос DNS")
	errProvider = errors.New("неизвестный провайдер DNS")
	// Up to 18 parallel measurements each request A and AAAA. Keep room
	// for other clients when the user tests a new plan while browsing.
	slots  = make(chan struct{}, 48)
	client = &http.Client{Transport: newProviderTransport(), Timeout: exchangeTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

// Providers returns a fresh slice in the stable order used for selection ties.
func Providers() []string {
	return []string{"google", "cloudflare", "quad9", "adguard", "mullvad", "controld", "digiges", "libredns", "uncensored"}
}

func bare(name dns.Name) string { return strings.ToLower(strings.TrimSuffix(name.String(), ".")) }
func parse(query []byte) (dns.Message, error) {
	var q dns.Message
	if len(query) > maxQuery || q.Unpack(query) != nil || q.Response || q.Truncated || q.OpCode != 0 || q.RCode != 0 ||
		len(q.Questions) != 1 || q.Questions[0].Class != dns.ClassINET || !netguard.ValidName(bare(q.Questions[0].Name)) ||
		len(q.Answers)+len(q.Authorities) != 0 || len(q.Additionals) > 1 {
		return q, errQuery
	}
	if len(q.Additionals) == 1 && (q.Additionals[0].Header.Type != dns.TypeOPT || q.Additionals[0].Header.Name.String() != ".") {
		return q, errQuery
	}
	return q, nil
}

func addressType(t dns.Type) bool { return t == dns.TypeA || t == dns.TypeAAAA }

// Exchange sends a single caller-approved IN A/AAAA question. Repack it to
// omit client-subnet options and other local metadata. Preserve the client ID.
func Exchange(ctx context.Context, provider string, query []byte) ([]byte, error) {
	q, err := parse(query)
	if err != nil {
		return nil, err
	}
	reply, err := exchange(ctx, client, provider, q)
	if err != nil {
		return nil, err
	}
	return reply.Pack()
}

func exchange(ctx context.Context, c *http.Client, provider string, q dns.Message) (dns.Message, error) {
	var reply dns.Message
	endpoint := providers[provider]
	if endpoint == "" {
		return reply, errProvider
	}
	question := q.Questions[0]
	if !addressType(question.Type) {
		return reply, errQuery
	}
	packet := dns.Message{Header: dns.Header{RecursionDesired: true}, Questions: q.Questions}
	wire, err := packet.Pack()
	if err != nil {
		return reply, errQuery
	}
	// Short bursts can exceed the upstream concurrency limit. Wait for one
	// of the running exchanges within the same overall timeout as the request.
	ctx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return reply, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return reply, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(wire))
	if err != nil {
		return reply, errDNS
	}
	req.Header.Set("Accept", wireType)
	req.Header.Set("Content-Type", wireType)
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return reply, ctx.Err()
		}
		return reply, errDNS
	}
	defer resp.Body.Close()
	typ, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || typ != wireType {
		return reply, errDNS
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if ctx.Err() != nil {
		return reply, ctx.Err()
	}
	if err != nil || len(body) > maxReply || reply.Unpack(body) != nil || !reply.Response || reply.Truncated ||
		reply.OpCode != 0 || reply.ID != packet.ID || len(reply.Questions) != 1 || reply.Questions[0].Type != question.Type ||
		reply.Questions[0].Class != dns.ClassINET || bare(reply.Questions[0].Name) != bare(question.Name) || !validAnswers(question, reply.Answers) {
		return dns.Message{}, errDNS
	}
	// No unrequested glue records, hints or options enter the local cache.
	reply.ID = q.ID
	reply.RecursionDesired = q.RecursionDesired
	reply.Questions = q.Questions
	reply.Authorities = nil
	reply.Additionals = nil
	// RFC 8484 §5.1. Account for time already spent in the HTTP cache
	// before publishing records to either the OS or the browser resolver.
	if age := resp.Header.Get("Age"); age != "" {
		seconds, err := strconv.ParseUint(strings.TrimSpace(age), 10, 32)
		for i := range reply.Answers {
			h := &reply.Answers[i].Header
			if err != nil || seconds >= uint64(h.TTL) {
				h.TTL = 0 // Unknown or exhausted freshness. Do not cache.
			} else {
				h.TTL -= uint32(seconds)
			}
		}
	}
	return reply, nil
}

// Follow only the requested CNAME chain, rejecting unrelated records,
// malformed aliases and private destinations before returning any bytes.
func validAnswers(q dns.Question, answers []dns.Resource) bool {
	name := bare(q.Name)
	consumed := 0
	for range 9 {
		alias := ""
		found := false
		for _, a := range answers {
			if bare(a.Header.Name) != name {
				continue
			}
			if a.Header.Class != dns.ClassINET {
				return false
			}
			consumed++
			var ip netip.Addr
			switch v := a.Body.(type) {
			case *dns.CNAMEResource:
				if alias != "" {
					return false
				}
				alias = bare(v.CNAME)
				if !netguard.ValidName(alias) {
					return false
				}
				continue
			case *dns.AResource:
				ip = netip.AddrFrom4(v.A)
			case *dns.AAAAResource:
				ip = netip.AddrFrom16(v.AAAA)
			default:
				return false
			}
			if a.Header.Type != q.Type || int(a.Header.Length) != ip.BitLen()/8 || !netguard.Public(ip) {
				return false
			}
			found = true
		}
		if alias == "" {
			return consumed == len(answers)
		}
		if found {
			return false
		}
		name = alias
	}
	return false
}

// Lookup requests both families in parallel. Return the shortest TTL along
// successful chains, leaving cache policy to the browser or the OS.
func Lookup(ctx context.Context, provider, host string) ([]netip.Addr, time.Duration, error) {
	return lookup(ctx, client, provider, host)
}

func lookup(ctx context.Context, c *http.Client, provider, host string) ([]netip.Addr, time.Duration, error) {
	return (Route{Primary: provider}).lookup(ctx, c, host)
}

func (r Route) lookup(ctx context.Context, c *http.Client, host string) ([]netip.Addr, time.Duration, error) {
	if !r.valid() {
		return nil, 0, errProvider
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if !netguard.ValidName(host) {
		return nil, 0, errQuery
	}
	name, err := dns.NewName(host + ".")
	if err != nil {
		return nil, 0, errQuery
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	answers := make(chan dns.Message, 2)
	for _, kind := range []dns.Type{dns.TypeA, dns.TypeAAAA} {
		go func() {
			q := dns.Message{Questions: []dns.Question{{Name: name, Type: kind, Class: dns.ClassINET}}}
			reply, err := r.exchange(ctx, c, q)
			if err != nil || reply.RCode != dns.RCodeSuccess {
				reply = dns.Message{}
			}
			answers <- reply
		}()
	}
	var ips []netip.Addr
	ttl := ^uint32(0)
	var grace <-chan time.Time
collect:
	for i := range 2 {
		select {
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		case <-grace:
			// Retry the missing family soon, without extending short TTLs.
			ttl = min(ttl, partialTTL)
			break collect
		case reply := <-answers:
			// A transport failure, invalid answer or DNS error is as temporary as
			// a timeout. Valid NOERROR/NODATA responses retain their normal TTL.
			if !reply.Response {
				ttl = min(ttl, partialTTL)
				continue
			}
			for _, a := range reply.Answers {
				ttl = min(ttl, a.Header.TTL)
				switch v := a.Body.(type) {
				case *dns.AResource:
					ips = append(ips, netip.AddrFrom4(v.A))
				case *dns.AAAAResource:
					ips = append(ips, netip.AddrFrom16(v.AAAA))
				}
			}
			// A stalled A or AAAA query must not consume the whole caller
			// budget once a validated public answer is available. Preserve
			// at least 95% of the remaining time for the slower family.
			if deadline, ok := ctx.Deadline(); ok && i == 0 && len(ips) > 0 {
				left := time.Until(deadline)
				grace = time.After(left - min(left/20, 100*time.Millisecond))
			}
		}
	}
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	if len(ips) == 0 {
		return nil, 0, errDNS
	}
	return ips, time.Duration(ttl) * time.Second, nil
}
