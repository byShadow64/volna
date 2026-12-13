package dnsroute

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func question(host string, kind dns.Type) dns.Message {
	return dns.Message{Header: dns.Header{ID: 91, RecursionDesired: true}, Questions: []dns.Question{{Name: dns.MustNewName(host + "."), Class: dns.ClassINET, Type: kind}}}
}
func wire(t *testing.T, m dns.Message) []byte {
	t.Helper()
	buf, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return buf
}

func resource(name dns.Name, ttl uint32, body dns.ResourceBody) dns.Resource {
	return dns.Resource{Header: dns.ResourceHeader{Name: name, Class: dns.ClassINET, TTL: ttl}, Body: body}
}

func mock(t *testing.T, endpoint string, modify func(*dns.Message)) *http.Client {
	t.Helper()
	return &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		data, err := io.ReadAll(req.Body)
		var m dns.Message
		if req.Method != "POST" || req.URL.String() != endpoint || req.Header.Get("Content-Type") != wireType || req.Header.Get("Accept") != wireType ||
			err != nil || m.Unpack(data) != nil || m.ID != 0 || len(m.Questions) != 1 || len(m.Additionals) != 0 {
			t.Error("bad DNS upload")
			return nil, errDNS
		}
		m.Response = true
		alias := dns.MustNewName("media.example.net.")
		var addr dns.ResourceBody = &dns.AResource{A: [4]byte{8, 8, 8, 8}}
		if m.Questions[0].Type == dns.TypeAAAA {
			addr = &dns.AAAAResource{AAAA: netip.MustParseAddr("2606:4700:4700::1111").As16()}
		}
		m.Answers = []dns.Resource{
			resource(m.Questions[0].Name, 13, &dns.CNAMEResource{CNAME: alias}),
			resource(alias, 58, addr),
		}
		if modify != nil {
			modify(&m)
		}
		buf, err := m.Pack()
		if err != nil {
			t.Error(err)
			return nil, errDNS
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {wireType}}, Body: io.NopCloser(bytes.NewReader(buf))}, nil
	})}
}

func TestProviders(t *testing.T) {
	for provider, endpoint := range map[string]string{
		"google":     "https://dns.google/dns-query",
		"cloudflare": "https://cloudflare-dns.com/dns-query",
		"quad9":      "https://dns.quad9.net/dns-query",
		"adguard":    "https://unfiltered.adguard-dns.com/dns-query",
		"mullvad":    "https://dns.mullvad.net/dns-query",
		"controld":   "https://freedns.controld.com/p0",
		"digiges":    "https://dns.digitale-gesellschaft.ch/dns-query",
		"libredns":   "https://doh.libredns.gr/dns-query",
		"uncensored": "https://anycast.uncensoreddns.org/dns-query",
	} {
		c := mock(t, endpoint, nil)
		start := time.Now()
		ips, ttl, err := lookup(t.Context(), c, provider, "Discord.com.")
		if err != nil || !validLife(start, ttl, 13*time.Second) || len(ips) != 2 || !slices.Contains(ips, netip.MustParseAddr("8.8.8.8")) || !slices.Contains(ips, netip.MustParseAddr("2606:4700:4700::1111")) {
			t.Fatal(ips, ttl, err)
		}
	}
	if _, _, err := Lookup(t.Context(), "", "discord.com"); err != errProvider {
		t.Fatal(err)
	}
	if _, _, err := Lookup(t.Context(), "google", "127.0.0.1"); err != errQuery {
		t.Fatal(err)
	}
	if _, err := Exchange(t.Context(), "http://not-allowed", wire(t, question("discord.com", dns.TypeA))); err != errProvider {
		t.Fatal(err)
	}
}

func TestRejectMalformed(t *testing.T) {
	q := question("discord.com", dns.TypeA)
	for _, modify := range []func(*dns.Message){
		func(m *dns.Message) { m.ID++ },
		func(m *dns.Message) { m.Answers = append(m.Answers, m.Answers[0]) },
		func(m *dns.Message) { m.Answers[1].Header.Name = m.Questions[0].Name },
		func(m *dns.Message) { m.Truncated = true },
		func(m *dns.Message) { m.Response = false },
		func(m *dns.Message) { m.Questions[0].Type = dns.TypeAAAA },
		func(m *dns.Message) { m.Questions[0].Name = dns.MustNewName("other.net.") },
		func(m *dns.Message) { m.Answers[0].Header.Class = 0 },
		func(m *dns.Message) { m.Answers[1].Header.Name = dns.MustNewName("other.net.") },
		func(m *dns.Message) { m.Answers[0].Body = &dns.CNAMEResource{CNAME: m.Questions[0].Name} },
		func(m *dns.Message) { m.Answers[1].Body = &dns.AResource{A: [4]byte{10, 0, 0, 1}} },
		func(m *dns.Message) { m.Answers[1].Body = &dns.AResource{A: [4]byte{169, 254, 169, 254}} },
		func(m *dns.Message) { m.Answers[1].Body = &dns.TXTResource{TXT: []string{"invalid"}} },
	} {
		if _, err := exchange(t.Context(), mock(t, providers["google"], modify), "google", q); err == nil {
			t.Fatal("accepted invalid answer")
		}
	}
	for _, s := range []string{"::1", "fc00::1", "::ffff:127.0.0.1"} {
		c := mock(t, providers["google"], func(m *dns.Message) { m.Answers[1].Body = &dns.AAAAResource{AAAA: netip.MustParseAddr(s).As16()} })
		if _, err := exchange(t.Context(), c, "google", question("discord.com", dns.TypeAAAA)); err == nil {
			t.Fatal(s)
		}
	}
	for _, bad := range []dns.Message{{}, {Questions: append(q.Questions, q.Questions...)}, {Questions: q.Questions, Header: dns.Header{Response: true}}, question("localhost", dns.TypeA)} {
		if _, err := parse(wire(t, bad)); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestNegativeAndBounded(t *testing.T) {
	c := mock(t, providers["cloudflare"], func(m *dns.Message) { m.RCode = dns.RCodeNameError; m.Answers = nil })
	q := question("discord.com", dns.TypeA)
	q.Additionals = []dns.Resource{{Header: dns.ResourceHeader{Name: dns.MustNewName("."), Class: 1232}, Body: &dns.OPTResource{Options: []dns.Option{{Code: 8, Data: []byte("private")}}}}}
	parsed, err := parse(wire(t, q))
	if err != nil {
		t.Fatal(err)
	}
	m, err := exchange(t.Context(), c, "cloudflare", parsed)
	if err != nil || m.ID != 91 || m.RCode != dns.RCodeNameError {
		t.Fatal(err, m)
	}
	c.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {wireType}}, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", maxReply+1)))}, nil
	})
	if _, err := exchange(t.Context(), c, "google", q); err != errDNS {
		t.Fatal(err)
	}
}

func TestLoopback(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, providers["quad9"], func(m *dns.Message) { calls.Add(1) })
	s, err := listen(0, c, func(host string) Route {
		if host == "discord.com" {
			return Route{Primary: "quad9"}
		}
		return Route{}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.udp.LocalAddr().String() != s.tcp.Addr().String() || !strings.HasPrefix(s.tcp.Addr().String(), "127.0.0.1:") {
		t.Fatal(s.tcp.Addr(), s.udp.LocalAddr())
	}
	for _, network := range []string{"tcp4", "udp4"} {
		conn, err := net.DialTimeout(network, s.tcp.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		for _, tc := range []struct {
			m    dns.Message
			code dns.RCode
		}{
			{question("Discord.COM", dns.TypeA), dns.RCodeSuccess},
			{question("discord.com", dns.TypeAAAA), dns.RCodeSuccess},
			{question("discord.com", dns.TypeHTTPS), dns.RCodeNotImplemented},
			{question("other.test", dns.TypeA), dns.RCodeRefused},
			{dns.Message{}, dns.RCodeFormatError},
		} {
			data := wire(t, tc.m)
			if network == "tcp4" {
				data = append(binary.BigEndian.AppendUint16(nil, uint16(len(data))), data...)
			}
			if _, err = conn.Write(data); err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 4096)
			if network == "tcp4" {
				if _, err = io.ReadFull(conn, b[:2]); err != nil {
					t.Fatal(err)
				}
				b = b[:binary.BigEndian.Uint16(b[:2])]
				_, err = io.ReadFull(conn, b)
			} else {
				var n int
				n, err = conn.Read(b)
				b = b[:n]
			}
			var m dns.Message
			if err != nil || m.Unpack(b) != nil || m.RCode != tc.code || m.ID != tc.m.ID || !m.Response {
				t.Fatalf("%v: %v, %v", network, err, m)
			}
			if tc.code == dns.RCodeSuccess && (len(m.Answers) != 2 || m.Answers[1].Header.TTL != 58) {
				t.Fatal(m)
			}
		}
		conn.Close()
	}
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
	b := wire(t, question("discord.com", dns.TypeA))
	b[2] |= 128
	if got := s.answer(b, true); len(got) != 0 {
		t.Fatal(got)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestUDPTruncation(t *testing.T) {
	c := mock(t, providers["google"], func(m *dns.Message) {
		for range 38 {
			m.Answers = append(m.Answers, m.Answers[1])
		}
	})
	s := &Server{client: c, ctx: t.Context(), selectRoute: func(string) Route { return Route{Primary: "google"} }}
	q := wire(t, question("discord.com", dns.TypeA))
	var reply dns.Message
	if err := reply.Unpack(s.answer(q, true)); err != nil || !reply.Truncated || len(reply.Answers) != 0 {
		t.Fatal(err, reply)
	}
	if err := reply.Unpack(s.answer(q, false)); err != nil || reply.Truncated || len(reply.Answers) != 40 {
		t.Fatal(err, reply)
	}
}

func TestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	c := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		cancel()
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	if _, _, err := lookup(ctx, c, "quad9", "discord.com"); err == nil {
		t.Fatal("expected cancelled lookup")
	}
}
