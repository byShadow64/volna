package dnsroute

import (
	"errors"
	"testing"

	dns "golang.org/x/net/dns/dnsmessage"
)

func TestStrictDNSNames(t *testing.T) {
	// Full Unicode lowercasing maps U+0130 to ASCII i. DNS comparison is
	// ASCII-only, so the original label must never enter an approved zone.
	const host = "d\u0130scord.com"
	if _, err := parse(wire(t, question(host, dns.TypeA))); !errors.Is(err, errQuery) {
		t.Errorf("non-ASCII DNS question accepted: %v", err)
	}
	c := mock(t, providers["google"], nil)
	if _, _, err := lookup(t.Context(), c, "google", host); !errors.Is(err, errQuery) {
		t.Errorf("non-ASCII lookup became a different host: %v", err)
	}
	for _, modify := range []func(*dns.Message){
		func(m *dns.Message) { m.Questions[0].Name = dns.MustNewName(host + ".") },
		func(m *dns.Message) { m.Answers[0].Header.Name = dns.MustNewName(host + ".") },
		func(m *dns.Message) {
			m.Answers[0].Body = &dns.CNAMEResource{CNAME: dns.MustNewName("med\u0130a.example.net.")}
		},
	} {
		c := mock(t, providers["google"], modify)
		if _, err := exchange(t.Context(), c, "google", question("DISCORD.com", dns.TypeA)); !errors.Is(err, errDNS) {
			t.Errorf("non-ASCII DNS response accepted: %v", err)
		}
	}
}

func TestOutOfRangeTTL(t *testing.T) {
	for _, ttl := range []uint32{1 << 31, 0xffffffff} {
		c := mock(t, providers["google"], func(m *dns.Message) { m.Answers[1].Header.TTL = ttl })
		reply, err := exchange(t.Context(), c, "google", question("discord.com", dns.TypeA))
		if err != nil || len(reply.Answers) != 2 || reply.Answers[1].Header.TTL != 0 {
			t.Errorf("invalid TTL %d forwarded, err %v", ttl, err)
		}
		ips, life, err := lookup(t.Context(), c, "google", "discord.com")
		if err != nil || len(ips) != 2 || life != 0 {
			t.Errorf("invalid TTL %d cached for %s, err %v", ttl, life, err)
		}
	}
}
