package resolver

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/netguard"
)

func withoutProxy() *Resolver {
	r := New(false)
	r.proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	return r
}

func TestValidity(t *testing.T) {
	for _, s := range []string{"", "localhost", "[::1]", "::1", "1.2.3.4", "foo..com", "-foo.com", "foo-.com", "discord.com:80", "discord.com.", "youtube.com\x00", "é.com", "a/b.com", "a_.com", "a@b.com", strings.Repeat("x", 64) + ".com"} {
		if netguard.ValidName(s) {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{"www.youtube.com", "Discord.COM", "r1---test.googlevideo.com"} {
		if !netguard.ValidName(s) {
			t.Errorf("rejected %q", s)
		}
	}
	ips := []netip.Addr{{}}
	for _, s := range strings.Fields(`
  0.1.2.3 100.64.0.1 100.127.255.255 10.1.2.3 127.9.9.9 169.254.169.254
  172.16.0.1 172.31.0.1 192.0.0.1 192.0.2.1 192.88.99.1 192.168.10.1
  198.18.1.1 198.19.1.1 198.51.100.1 203.0.113.1 224.0.0.1 255.255.255.254
  :: ::1 ::ffff:127.0.0.1 ::ffff:10.0.0.1 ::ffff:192.168.1.1 fc00::1 ff00::1
  2001:db8::1 2002::1 3fff::1 2001::1 64:ff9b::ff 100::1 fe80::1 2606:4700::1%12
  ::ffff:8.8.8.8 8.8.8.8 2606:4700:4700::1111`) {
		ips = append(ips, netip.MustParseAddr(s))
	}
	want := []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("2606:4700:4700::1111")}
	if got := publicOnly(ips); !slices.Equal(got, want) {
		t.Fatalf("publicOnly = %v", got)
	}
}

func TestDialValidatedLiterals(t *testing.T) {
	r := withoutProxy()
	r.lookup = func(ctx context.Context, s string) ([]netip.Addr, time.Duration, error) {
		if s != "discord.com" {
			t.Errorf("unexpected lookup %q", s)
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("2606:4700:4700::1111")}, 0, nil
	}
	var attempts atomic.Int32
	r.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		attempts.Add(1)
		if network != "tcp" {
			t.Errorf("unexpected network %s", network)
		}
		switch addr {
		case "8.8.8.8:443":
			return nil, errDial
		case "[2606:4700:4700::1111]:443":
			a, b := net.Pipe()
			b.Close()
			return a, nil
		default:
			t.Errorf("unexpected dial %s", addr)
			return nil, errDial
		}
	}
	c, err := r.Dial(t.Context(), "Discord.COM")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if attempts.Load() != 2 {
		t.Fatal(attempts.Load())
	}
	if _, err := r.Dial(t.Context(), "127.0.0.1"); !errors.Is(err, errDNS) {
		t.Fatal(err)
	}
}

func TestDualStackRaceClosesLoser(t *testing.T) {
	r := withoutProxy()
	r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("2606:4700:4700::1111")}, 0, nil
	}
	peers := make(chan net.Conn, 2)
	both := make(chan struct{})
	r.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
		a, b := net.Pipe()
		peers <- b
		if addr == "8.8.8.8:443" {
			<-both
		} else {
			close(both)
		}
		return a, nil
	}
	c, err := r.Dial(t.Context(), "discord.com")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	for range 2 {
		b := <-peers
		defer b.Close()
		b.SetReadDeadline(time.Now().Add(time.Second))
		if _, err := b.Read(make([]byte, 1)); err != io.EOF {
			t.Fatalf("connection leaked: %v", err)
		}
	}
}

func TestSharedQuery(t *testing.T) {
	r := withoutProxy()
	var count atomic.Int32
	release := make(chan struct{})
	started := make(chan struct{}, 2)
	r.lookup = func(ctx context.Context, _ string) ([]netip.Addr, time.Duration, error) {
		count.Add(1)
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		case <-release:
			return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, time.Hour, nil
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := make(chan error, 1)
	second := make(chan error, 1)
	const host = "discord.com"
	go func() { _, _, err := r.resolve(ctx, host, nil); first <- err }()
	<-started
	go func() { _, _, err := r.resolve(t.Context(), host, nil); second <- err }()
	for deadline := time.Now().Add(time.Second); ; {
		r.mu.Lock()
		p := r.flights[host]
		joined := p != nil && p.waiters == 2
		r.mu.Unlock()
		if joined {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("did not share lookup")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-first; err != context.Canceled {
		t.Fatal(err)
	}
	close(release)
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.resolve(t.Context(), host, nil); err != nil {
		t.Fatal(err)
	}
	if count.Load() != 1 {
		t.Fatalf("duplicate lookup %d", count.Load())
	}
	r.mu.Lock()
	cached := r.cache[host]
	if time.Until(cached.expires) > 2*time.Minute {
		t.Errorf("ttl not capped")
	}
	cached.expires = time.Time{}
	r.cache[host] = cached
	r.mu.Unlock()
	if _, _, err := r.resolve(t.Context(), host, nil); err != nil {
		t.Fatal(err)
	}
	if count.Load() != 2 {
		t.Fatal("did not refresh")
	}
}

func TestLastWaiterAborts(t *testing.T) {
	r := withoutProxy()
	stopped := make(chan struct{})
	started := make(chan struct{})
	r.lookup = func(ctx context.Context, _ string) ([]netip.Addr, time.Duration, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil, 0, ctx.Err()
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { <-started; cancel() }()
	if _, err := r.Dial(ctx, "discord.com"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("lookup outlived last waiter")
	}
}

func TestNoNegativeOrZeroTTLCache(t *testing.T) {
	r := withoutProxy()
	var count atomic.Int32
	r.lookup = func(ctx context.Context, _ string) ([]netip.Addr, time.Duration, error) {
		if count.Add(1) == 1 {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, time.Minute, nil
		}
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, 0, nil
	}
	for i := range 3 {
		answer, _, err := r.resolve(t.Context(), "discord.com", nil)
		ips := answer.ips
		if (i == 0) != (err != nil) {
			t.Fatalf("%d: %v %v", i, ips, err)
		}
	}
	if count.Load() != 3 {
		t.Fatal(count.Load())
	}
}

func TestSecureProfileUsesCancellableDoH(t *testing.T) {
	// Exercise the real provider path without sending a query. dnsroute
	// validates the provider and hostname before checking cancellation.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, r := range []*Resolver{New(true), WithLookup(nil)} {
		ips, ttl, err := r.lookup(ctx, "discord.com")
		if !r.secure || len(ips) != 0 || ttl != 0 || err != context.Canceled {
			t.Fatalf("secure path: addresses %v, TTL %v, error %v", ips, ttl, err)
		}
	}
}

func TestSecureLookupFailureAndRecovery(t *testing.T) {
	// DNS packet validation is covered by dnsroute. Check the browser layer
	// never dials on failure, never leaks provider errors, and retries another
	// encrypted lookup before using either address family.
	var calls atomic.Int32
	v4 := netip.MustParseAddr("8.8.8.8")
	v6 := netip.MustParseAddr("2606:4700:4700::1111")
	r := WithLookup(func(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 2*time.Second || host != "discord.com" {
			t.Errorf("unexpected lookup parameters: %s %v", host, deadline)
		}
		if calls.Add(1) == 1 {
			return nil, 0, errors.New("private provider details")
		}
		return []netip.Addr{v6, v4}, 4 * time.Second, nil
	})
	r.proxy = withoutProxy().proxy
	r.dial = func(context.Context, string, string) (net.Conn, error) {
		t.Error("attempted to dial after encrypted lookup failed")
		return nil, errDial
	}
	if conn, err := r.Dial(t.Context(), "Discord.COM"); conn != nil || err != errDNS || calls.Load() != 1 {
		t.Fatalf("failed lookup: connection %v, error %v, lookups %d", conn, err, calls.Load())
	}
	for i := range 2 {
		answer, cached, err := r.resolve(t.Context(), "discord.com", nil)
		ips := answer.ips
		if err != nil || !slices.Equal(ips, []netip.Addr{v4, v6}) || cached != (i == 1) || calls.Load() != 2 {
			t.Fatalf("recovery: addresses %v, cached %v, error %v, lookups %d", ips, cached, err, calls.Load())
		}
	}
}

func TestWithLookup(t *testing.T) {
	var count atomic.Int32
	r := WithLookup(func(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
		count.Add(1)
		return []netip.Addr{netip.MustParseAddr("10.1.1.1")}, time.Minute, nil
	})
	r.proxy = http.ProxyURL(&url.URL{Scheme: "https", Host: "proxy.example"})
	if _, err := r.Dial(t.Context(), "discord.com"); err != errSecureProxy || count.Load() != 0 {
		t.Fatal(err, count.Load())
	}
	r.proxy = withoutProxy().proxy
	if _, err := r.Dial(t.Context(), "discord.com"); err != errDNS || count.Load() != 1 {
		t.Fatal(err, count.Load())
	}
	if UsesProxy("localhost") {
		t.Fatal("localhost must not use a proxy")
	}
}

func TestPreferredAddressIsScopedToCurrentLookup(t *testing.T) {
	r := withoutProxy()
	host := "discord.com"
	v4, other := netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("1.1.1.1")
	v6 := netip.MustParseAddr("2606:4700:4700::1111")
	ips := dialOrder([]netip.Addr{v6, v4, other}, netip.Addr{})
	if !slices.Equal(ips, []netip.Addr{v4, v6, other}) {
		t.Fatalf("unexpected default order %v", ips)
	}
	expires := time.Now().Add(time.Minute)
	r.cache[host] = entry{ips: ips, expires: expires}
	r.prefer(host, ips, v6)
	if got := r.cache[host]; !slices.Equal(got.ips, []netip.Addr{v6, v4, other}) || got.expires != expires {
		t.Fatalf("unexpected preferred entry %v", got)
	}
	if ips[0] != v4 {
		t.Fatal("address order changed under a concurrent caller")
	}
	r.cache[host] = entry{ips: []netip.Addr{v4}, expires: expires}
	r.prefer(host, ips, other)
	if got := r.cache[host].ips; !slices.Equal(got, []netip.Addr{v4}) {
		t.Fatalf("late winner changed fresh DNS answer %v", got)
	}
}
