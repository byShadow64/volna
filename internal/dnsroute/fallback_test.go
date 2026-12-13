//go:build go1.25

package dnsroute

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	dns "golang.org/x/net/dns/dnsmessage"
)

// Dispatch only to local transports. Count the two providers separately so
// even a successful response cannot mask an unnecessary disclosure.
func fallbackClient(t *testing.T, primary, backup http.RoundTripper, wantPrimary, wantBackup int32) *http.Client {
	t.Helper()
	var first, second atomic.Int32
	t.Cleanup(func() {
		if first.Load() != wantPrimary || second.Load() != wantBackup {
			t.Errorf("primary/backup requests %d/%d, want %d/%d", first.Load(), second.Load(), wantPrimary, wantBackup)
		}
	})
	return &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case providers["google"]:
			first.Add(1)
			return primary.RoundTrip(req)
		case providers["quad9"]:
			second.Add(1)
			return backup.RoundTrip(req)
		default:
			t.Error("unexpected DNS provider", req.URL)
			return nil, errProvider
		}
	})}
}

func TestBrowserFallback(t *testing.T) {
	r := Route{Primary: "google", Backup: "quad9"}
	for _, tc := range []struct {
		name    string
		change  func(*dns.Message)
		retries int32
	}{
		{"healthy", nil, 0},
		{"only failed family", func(m *dns.Message) {
			if m.Questions[0].Type == dns.TypeA {
				m.RCode, m.Answers = dns.RCodeServerFailure, nil
			}
		}, 1},
		{"mismatched transaction IDs", func(m *dns.Message) { m.ID++ }, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := mock(t, providers[r.Primary], tc.change)
			second := mock(t, providers[r.Backup], func(m *dns.Message) {
				m.Answers[0].Header.TTL = 7
			})
			c := fallbackClient(t, first.Transport, second.Transport, 2, tc.retries)
			start := time.Now()
			ips, ttl, err := r.lookup(t.Context(), c, "Discord.COM.")
			wantTTL := 13 * time.Second
			if tc.retries != 0 {
				wantTTL = 7 * time.Second
			}
			if err != nil || !validLife(start, ttl, wantTTL) || len(ips) != 2 || !slices.Contains(ips, netip.MustParseAddr("8.8.8.8")) ||
				!slices.Contains(ips, netip.MustParseAddr("2606:4700:4700::1111")) {
				t.Fatal(ips, ttl, err)
			}
		})
	}
}

func TestWindowsFallback(t *testing.T) {
	primary := func(change func(*dns.Message)) http.RoundTripper {
		return mock(t, providers["google"], change).Transport
	}
	negative := func(code dns.RCode) http.RoundTripper {
		return primary(func(m *dns.Message) { m.RCode, m.Answers = code, nil })
	}
	unavailable := roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("unavailable"))}, nil
	})
	malformed := primary(func(m *dns.Message) { m.Questions[0].Name = dns.MustNewName("other.test.") })
	for _, tc := range []struct {
		name                  string
		first                 http.RoundTripper
		manual, invalidBackup bool
		retries               int32
		code                  dns.RCode
		answers               int
	}{
		{"healthy", primary(nil), false, false, 0, dns.RCodeSuccess, 2},
		{"SERVFAIL", negative(dns.RCodeServerFailure), false, false, 1, dns.RCodeSuccess, 2},
		{"HTTP 503", unavailable, false, false, 1, dns.RCodeSuccess, 2},
		{"malformed", malformed, false, false, 1, dns.RCodeSuccess, 2},
		{"unsafe backup", malformed, false, true, 1, dns.RCodeServerFailure, 0},
		{"manual HTTP failure", unavailable, true, false, 0, dns.RCodeServerFailure, 0},
		{"manual SERVFAIL", negative(dns.RCodeServerFailure), true, false, 0, dns.RCodeServerFailure, 0},
		{"NXDOMAIN", negative(dns.RCodeNameError), false, false, 0, dns.RCodeNameError, 0},
		{"NODATA", negative(dns.RCodeSuccess), false, false, 0, dns.RCodeSuccess, 0},
		{"REFUSED", negative(dns.RCodeRefused), false, false, 0, dns.RCodeRefused, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Route{Primary: "google", Backup: "quad9"}
			if tc.manual {
				r.Backup = ""
			}
			second := mock(t, providers["quad9"], func(m *dns.Message) {
				if tc.invalidBackup {
					m.Answers[1].Body = &dns.AResource{A: [4]byte{127, 0, 0, 1}}
				}
			})
			c := fallbackClient(t, tc.first, second.Transport, 2, 2*tc.retries)
			s := Server{ctx: t.Context(), client: c, selectRoute: func(host string) Route {
				if host != "discord.com" {
					t.Fatalf("unexpected host %q", host)
				}
				return r
			}}
			q := question("Discord.COM", dns.TypeA)
			for _, udp := range []bool{false, true} {
				q.ID++
				var reply dns.Message
				if err := reply.Unpack(s.answer(wire(t, q), udp)); err != nil || !reply.Response ||
					reply.ID != q.ID || !slices.Equal(reply.Questions, q.Questions) || reply.RCode != tc.code || len(reply.Answers) != tc.answers {
					t.Fatalf("udp=%t: %v, %v", udp, reply, err)
				}
			}
		})
	}
}

func hangUntilCanceled(req *http.Request) (*http.Response, error) {
	<-req.Context().Done()
	return nil, req.Context().Err()
}

func TestFallbackSharesDeadline(t *testing.T) {
	r := Route{Primary: "google", Backup: "quad9"}
	synctest.Test(t, func(t *testing.T) {
		backup := mock(t, providers[r.Backup], nil)
		c := fallbackClient(t, roundTrip(hangUntilCanceled), backup.Transport, 2, 2)
		ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
		defer cancel()
		start := time.Now()
		ips, _, err := r.lookup(ctx, c, "discord.com")
		if err != nil || len(ips) != 2 || time.Since(start) != 300*time.Millisecond {
			t.Fatal("late backup", ips, err, time.Since(start))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		c := fallbackClient(t, roundTrip(hangUntilCanceled), roundTrip(hangUntilCanceled), 1, 1)
		s := Server{ctx: t.Context(), client: c, selectRoute: func(string) Route { return r }}
		start := time.Now()
		q := question("discord.com", dns.TypeAAAA)
		var reply dns.Message
		if err := reply.Unpack(s.answer(wire(t, q), true)); err != nil || reply.RCode != dns.RCodeServerFailure ||
			reply.ID != q.ID || time.Since(start) != exchangeTimeout {
			t.Fatal("combined timeout", reply, err, time.Since(start))
		}
	})
}

func TestFallbackCanceledAndInvalid(t *testing.T) {
	r := Route{Primary: "google", Backup: "quad9"}
	synctest.Test(t, func(t *testing.T) {
		c := fallbackClient(t, roundTrip(hangUntilCanceled), roundTrip(hangUntilCanceled), 2, 0)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { time.Sleep(100 * time.Millisecond); cancel() }()
		ips, _, err := r.lookup(ctx, c, "discord.com")
		if !errors.Is(err, context.Canceled) || len(ips) != 0 {
			t.Fatal(ips, err)
		}
	})
	c := fallbackClient(t, roundTrip(hangUntilCanceled), roundTrip(hangUntilCanceled), 0, 0)
	for _, bad := range []Route{{}, {Primary: "google", Backup: "google"}, {Primary: "google", Backup: "unknown"}} {
		if _, _, err := bad.lookup(t.Context(), c, "discord.com"); !errors.Is(err, errProvider) {
			t.Fatal("invalid route", bad, err)
		}
	}
	if _, err := r.exchange(t.Context(), c, question("discord.com", dns.TypeHTTPS)); !errors.Is(err, errQuery) {
		t.Fatal("invalid query", err)
	}
}

func TestBrowserFallbackStopsOnNegativeAnswers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		backup string
		code   dns.RCode
	}{
		{"manual SERVFAIL", "", dns.RCodeServerFailure},
		{"NXDOMAIN", "quad9", dns.RCodeNameError},
		{"NODATA", "quad9", dns.RCodeSuccess},
		{"REFUSED", "quad9", dns.RCodeRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := mock(t, providers["google"], func(m *dns.Message) {
				m.Answers, m.RCode = nil, tc.code
			})
			second := mock(t, providers["quad9"], nil)
			c := fallbackClient(t, first.Transport, second.Transport, 2, 0)
			r := Route{Primary: "google", Backup: tc.backup}
			if ips, _, err := r.lookup(t.Context(), c, "discord.com"); !errors.Is(err, errDNS) || len(ips) != 0 {
				t.Fatal(ips, err)
			}
		})
	}
}
