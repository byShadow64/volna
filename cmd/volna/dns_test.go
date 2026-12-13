package main

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/app"
	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/native"
)

func TestBrowserDNSIsolation(t *testing.T) {
	h, err := native.Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	plan := catalog.Plan{"video": {Provider: "google"}}
	for _, scope := range []string{"windows", "", "Windows"} {
		if off, err := enableDNS(h, false, plan, scope); err == nil || off != nil {
			t.Fatalf("allowed unprivileged %q scope", scope)
		}
	}
	invalid := catalog.Plan{"video": {Provider: "missing"}}
	if off, err := enableDNS(h, true, invalid, "browser"); off != nil || err == nil || h.Address() != "" {
		t.Fatal("invalid provider enabled")
	}
	off, err := browserDNS(h, plan, func(string) bool { return false })
	if err != nil || h.Address() == "" || !slices.Equal(h.RoutedHosts(), plan.Domains()) {
		t.Fatalf("activation: %v, %v", err, h.RoutedHosts())
	}
	next := catalog.Plan{"ai": {Provider: "cloudflare"}}
	_, err = browserDNS(h, next, func(host string) bool { return host == "claude.ai" })
	if err == nil || !strings.Contains(err.Error(), "HTTPS_PROXY") || !slices.Equal(h.RoutedHosts(), plan.Domains()) {
		t.Fatalf("proxy conflict changed active DNS: %v, %v", err, h.RoutedHosts())
	}
	if err = off(); err != nil || h.Address() != "" || len(h.RoutedHosts()) != 0 {
		t.Fatalf("browser DNS still active: %v", err)
	}
}

type testDNSListener struct {
	closed bool
}

func (l *testDNSListener) Addr() netip.AddrPort { return netip.MustParseAddrPort("[::1]:53") }
func (l *testDNSListener) Close() error {
	l.closed = true
	return nil
}

func TestDNSListenerLifetime(t *testing.T) {
	busy := errors.New("port unavailable")
	if off, err := (ruleGuard{}).bind(nil, busy); off != nil || !errors.Is(err, busy) {
		t.Fatal("listener failure did not prevent rule activation", err)
	}
	for _, scenario := range []string{"activation refused", "rollback pending", "activated"} {
		t.Run(scenario, func(t *testing.T) {
			dns := new(testDNSListener)
			zones := []string{"example.test"}
			conflict, pending := errors.New("conflict"), errors.New("cleanup")
			attempts := 0
			cleanup := func() error {
				if dns.closed {
					t.Fatal("DNS closed before cleanup confirmed")
				}
				attempts++
				if attempts == 1 {
					return pending
				}
				return nil
			}
			apply := func(domains []string, addr netip.AddrPort) (func() error, error) {
				if !slices.Equal(domains, zones) || addr != dns.Addr() {
					t.Fatalf("wrong rules: %v, %v", domains, addr)
				}
				switch scenario {
				case "activation refused":
					return nil, conflict
				case "rollback pending":
					return nil, errors.Join(conflict, pending)
				default:
					return cleanup, nil
				}
			}
			guard := ruleGuard{
				domains: zones, apply: apply, cleanup: cleanup,
				pending: func(err error) bool { return errors.Is(err, pending) },
			}
			off, err := guard.bind(dns, nil)
			switch scenario {
			case "activation refused":
				if !errors.Is(err, conflict) || off != nil || !dns.closed || attempts != 0 {
					t.Fatal("failed activation leaked a listener or tried to remove unrelated rules")
				}
				return
			case "rollback pending":
				var deferred *app.DNSCleanupError
				if !errors.As(err, &deferred) || !errors.Is(err, pending) || !errors.Is(err, conflict) || off != nil {
					t.Fatalf("missing retry or original cause: %v", err)
				}
				off = deferred.Retry
			default:
				if err != nil || off == nil {
					t.Fatalf("activation failed: %v", err)
				}
			}
			if err := off(); !errors.Is(err, pending) || dns.closed {
				t.Fatalf("failed cleanup lost listener: %v", err)
			}
			if err := off(); err != nil || !dns.closed || attempts != 2 {
				t.Fatalf("cleanup retry did not close listener: %v", err)
			}
		})
	}
}
