package dnsroute

import (
	"net/http"
	"testing"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

// On a real clock, the first answer arrived between start and now.
// Its remaining lifetime must stay within the corresponding interval.
func validLife(start time.Time, got, advertised time.Duration) bool {
	return got >= max(0, advertised-time.Since(start)) && got <= advertised
}

func TestDoHAgeReducesRecordLifetimes(t *testing.T) {
	// mock returns a CNAME with a TTL of 13 and an address with a TTL of 58.
	for _, tc := range []struct {
		age            string
		alias, address uint32
	}{
		{"0", 13, 58},
		{"12", 1, 46},
		{"13", 0, 45},
		{"60", 0, 0},
		{"4294967296", 0, 0},
		{"invalid", 0, 0},
	} {
		t.Run(tc.age, func(t *testing.T) {
			c := mock(t, providers["google"], nil)
			transport := c.Transport
			c.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
				resp, err := transport.RoundTrip(req)
				if err == nil {
					resp.Header.Set("Age", tc.age)
				}
				return resp, err
			})
			reply, err := exchange(t.Context(), c, "google", question("discord.com", dns.TypeA))
			if err != nil || len(reply.Answers) != 2 || reply.Answers[0].Header.TTL != tc.alias || reply.Answers[1].Header.TTL != tc.address {
				t.Fatalf("unexpected DNS records: %v, %v", reply.Answers, err)
			}
			start := time.Now()
			ips, ttl, err := lookup(t.Context(), c, "google", "discord.com")
			if err != nil || len(ips) != 2 || !validLife(start, ttl, time.Duration(tc.alias)*time.Second) {
				t.Fatal(ips, ttl, err)
			}
		})
	}
}
