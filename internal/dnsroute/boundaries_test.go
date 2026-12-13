package dnsroute

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

func TestExchangeWireValidationAndRedirects(t *testing.T) {
	q := question("discord.com", dns.TypeA)
	bad := q
	bad.Additionals = []dns.Resource{resource(q.Questions[0].Name, 1, &dns.TXTResource{TXT: []string{"ignored"}})}
	if _, err := Exchange(t.Context(), "google", wire(t, bad)); !errors.Is(err, errQuery) {
		t.Fatal(err)
	}
	bad = question("discord.com", dns.TypeA)
	bad.Questions[0].Name = dns.MustNewName("invalid")
	if _, err := exchange(t.Context(), nil, "google", bad); !errors.Is(err, errQuery) {
		t.Fatal(err)
	}

	// Install an in-memory provider for the exported wire API. A redirect
	// must never disclose the question to another server, even over HTTPS.
	prev := client.Transport
	defer func() { client.Transport = prev }()
	client.Transport = mock(t, providers["google"], nil).Transport
	out, err := Exchange(t.Context(), "google", wire(t, q))
	var ans dns.Message
	if err != nil || ans.Unpack(out) != nil || ans.ID != q.ID || len(ans.Answers) != 2 {
		t.Fatal(ans, err)
	}
	attempts := 0
	client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		attempts++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://other.invalid/"}}, Body: http.NoBody}, nil
	})
	if _, err := Exchange(t.Context(), "google", wire(t, q)); !errors.Is(err, errDNS) || attempts != 1 {
		t.Fatal(attempts, err)
	}
}

func TestPostCancellationAndInvalidConfiguration(t *testing.T) {
	q := question("discord.com", dns.TypeA)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := postDNS(ctx, nil, "google", q, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, _, err := (Route{Primary: "google"}).Lookup(ctx, "discord.com"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	c := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) { return nil, errors.New("network offline") })}
	if _, err := postDNS(t.Context(), c, "google", q, nil); !errors.Is(err, errDNS) {
		t.Fatal(err)
	}

	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	c = mock(t, providers["google"], func(m *dns.Message) { cancel() })
	if _, err := postDNS(ctx, c, "google", q, wire(t, dns.Message{Questions: q.Questions})); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestProviderRefusesUnpinnedAndCanceledDials(t *testing.T) {
	tr := newProviderTransport()
	for _, target := range []string{"http://dns.google/", "https://user@dns.google/", "https://other.example/"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tr.RoundTrip(req); !errors.Is(err, errProvider) {
			t.Fatal(err)
		}
	}
	if _, err := directTransport(nil).DialTLSContext(t.Context(), "tcp", "dns.google:443"); !errors.Is(err, errProvider) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := dialProvider(ctx, "dns.google:443", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := connectTLS(ctx, "dns.google", netip.MustParseAddr("127.0.0.1")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestListenerFailurePrivacy(t *testing.T) {
	if s, err := Listen(nil); s != nil || !errors.Is(err, errProvider) {
		t.Fatal(s, err)
	}
	var failures listenFailures
	if failures.diagnostic("") != errListen {
		t.Fatal("empty failure detail")
	}
	failures.record("UDP4", errors.New("secret path"))
	if msg := failures.diagnostic("").Error(); strings.Contains(msg, "secret") || !strings.Contains(msg, "UDP4 unknown") {
		t.Fatal(msg)
	}
	if msg := failures.diagnostic("UDP4 " + strings.Repeat("x", 280)).Error(); !strings.HasSuffix(msg, "...)") || len(msg) > len(errListen.Error())+3+192 {
		t.Fatal(msg)
	}
}

func TestCanceledLateTLSWinner(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	peer, late := net.Pipe()
	defer peer.Close()
	conn, err := dialProvider(ctx, "dns.mullvad.net:443", func(context.Context, string, netip.Addr) (net.Conn, error) {
		cancel()
		return late, nil
	})
	if conn != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(conn, err)
	}
	peer.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := peer.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatal("canceled TLS handshake left an open socket")
	}
}
