package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
)

func dnsRequest(scope, provider string) Request {
	return Request{Action: "dns", Scope: scope, DNS: map[string]string{"ai": provider}}
}

func dnsPlan(_ context.Context, choices map[string]string) (catalog.Plan, error) {
	return catalog.Plan{"ai": {Provider: choices["ai"], Passed: 2, Total: 2, Ms: 12}}, nil
}

func TestDNSIndependentLifecycle(t *testing.T) {
	var events []string
	c, e := setup(t, System{
		Supported: true, SelectDNS: dnsPlan,
		EnableDNS: func(p catalog.Plan, scope string) (func() error, error) {
			key := scope + "/" + p["ai"].Provider
			events = append(events, "on "+key)
			return func() error { events = append(events, "off "+key); return nil }, nil
		},
	})
	startOriginal(t, c)
	begin(t, c, dnsRequest("browser", "google"))
	s := finish(t, c)
	requireOriginal(t, s)
	if s.Error != "" || s.Scope != "browser" || s.DNS["ai"].Provider != "google" {
		t.Fatalf("DNS not enabled: %+v", s)
	}
	begin(t, c, request("stop"))
	if s = finish(t, c); s.Active != nil || s.DNS != nil || s.Scope != "" || s.Error != "" {
		t.Fatalf("stop left profile or DNS active: %+v", s)
	}
	startOriginal(t, c)
	begin(t, c, dnsRequest("windows", "quad9"))
	if s = finish(t, c); s.Scope != "windows" || s.DNS["ai"].Provider != "quad9" {
		t.Fatalf("DNS scope not changed: %+v", s)
	}
	for range 2 {
		begin(t, c, Request{Action: "dns-off"})
		s = finish(t, c)
		requireOriginal(t, s)
		if len(s.DNS) != 0 || s.Scope != "" || s.Error != "" || !e.last.running() {
			t.Fatalf("DNS cleanup disturbed live profile: %+v", s)
		}
	}
	begin(t, c, dnsRequest("browser", "cloudflare"))
	finish(t, c)
	if err := c.Close(); err != nil || e.last.running() || len(c.Snapshot().DNS) != 0 {
		t.Fatalf("close: %v, state %+v", err, c.Snapshot())
	}
	want := []string{"on browser/google", "off browser/google", "on windows/quad9", "off windows/quad9", "on browser/cloudflare", "off browser/cloudflare"}
	if !slices.Equal(events, want) {
		t.Fatalf("DNS lifecycle: %v", events)
	}
}

func TestDNSRejectsInvalidRequests(t *testing.T) {
	c, _ := setup(t, System{
		SelectDNS: dnsPlan,
		EnableDNS: func(catalog.Plan, string) (func() error, error) {
			t.Error("invalid request reached activation")
			return nil, errors.New("invalid request")
		},
	})
	for _, req := range []Request{
		dnsRequest("windows", "google"), // No admin rights.
		dnsRequest("unknown", "google"),
		dnsRequest("browser", "unknown"),
		{Action: "dns", Scope: "browser"},
		{Action: "dns", Scope: "browser", DNS: map[string]string{"unknown": "auto"}},
	} {
		if c.Start(req) == nil {
			t.Fatalf("accepted invalid request %+v", req)
		}
	}
	missing, _ := setup(t, System{})
	if missing.Start(dnsRequest("browser", "google")) == nil {
		t.Fatal("enabled DNS without integration")
	}
}

func TestDNSReplacementRollback(t *testing.T) {
	for _, failure := range []string{"lookup", "disable", "enable", "restore"} {
		t.Run(failure, func(t *testing.T) {
			enables, disables := 0, 0
			c, _ := setup(t, System{
				Supported: true,
				SelectDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
					if failure == "lookup" && choices["ai"] == "quad9" {
						return nil, errors.New("lookup failed")
					}
					return dnsPlan(ctx, choices)
				},
				EnableDNS: func(plan catalog.Plan, scope string) (func() error, error) {
					enables++
					if scope == "windows" {
						return nil, errors.New("enable failed")
					}
					if failure == "restore" && enables > 1 {
						return nil, errors.New("restore failed")
					}
					if scope != "browser" || plan["ai"].Provider != "google" {
						t.Errorf("unexpected rollback: %v %v", scope, plan)
					}
					return func() error {
						disables++
						if failure == "disable" && disables == 1 {
							return errors.New("disable failed")
						}
						return nil
					}, nil
				},
			})
			begin(t, c, dnsRequest("browser", "google"))
			finish(t, c)
			begin(t, c, dnsRequest("windows", "quad9"))
			s := finish(t, c)
			if !strings.Contains(s.Error, failure+" failed") {
				t.Fatalf("lost failure: %+v", s)
			}
			if failure == "restore" {
				if !strings.Contains(s.Error, "enable failed") || len(s.DNS) > 0 || s.Scope != "" {
					t.Fatalf("misreported failed rollback: %+v", s)
				}
			} else if s.Scope != "browser" || s.DNS["ai"].Provider != "google" {
				t.Fatalf("lost working DNS: %+v", s)
			}
			if failure == "lookup" && (enables != 1 || disables != 0) ||
				failure == "disable" && (enables != 1 || disables != 1) ||
				(failure == "enable" || failure == "restore") && (enables != 3 || disables != 1) {
				t.Fatalf("unexpected replacement: enabled %d, disabled %d", enables, disables)
			}
			// A failed cleanup must leave the original undo callback available.
			begin(t, c, Request{Action: "dns-off"})
			s = finish(t, c)
			if s.Error != "" || len(s.DNS) > 0 || failure == "disable" && disables != 2 {
				t.Fatalf("cleanup retry: %+v, disables %d", s, disables)
			}
		})
	}
}

func TestBrowserDNSAtomicReplacement(t *testing.T) {
	var events []string
	c, _ := setup(t, System{
		SelectDNS: dnsPlan,
		EnableDNS: func(plan catalog.Plan, scope string) (func() error, error) {
			provider := plan["ai"].Provider
			events = append(events, "set "+provider)
			if provider == "cloudflare" {
				return nil, errors.New("replacement failed")
			}
			return func() error {
				events = append(events, "remove "+provider)
				return nil
			}, nil
		},
	})
	for _, provider := range []string{"google", "google", "quad9"} {
		begin(t, c, dnsRequest("browser", provider))
		if s := finish(t, c); s.Error != "" || s.Scope != "browser" || s.DNS["ai"].Provider != provider {
			t.Fatal(s)
		}
	}
	begin(t, c, dnsRequest("browser", "cloudflare"))
	if s := finish(t, c); s.Error != "replacement failed" || s.Scope != "browser" || s.DNS["ai"].Provider != "quad9" {
		t.Fatalf("failed replacement disturbed the previous plan: %+v", s)
	}
	begin(t, c, Request{Action: "dns-off"})
	if s := finish(t, c); s.Error != "" || s.Scope != "" || len(s.DNS) != 0 {
		t.Fatal(s)
	}
	want := []string{"set google", "set google", "set quad9", "set cloudflare", "remove quad9"}
	if !slices.Equal(events, want) {
		t.Fatalf("unexpected intermediate removal or rollback: %v", events)
	}
}

func TestDNSCancelWhileSelecting(t *testing.T) {
	for _, action := range []string{"cancel", "close"} {
		t.Run(action, func(t *testing.T) {
			entered := make(chan struct{})
			enables, disables := 0, 0
			c, _ := setup(t, System{
				SelectDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
					if choices["ai"] == "quad9" {
						close(entered)
						<-ctx.Done()
					}
					// Even a successful lookup delivered late must not commit.
					return dnsPlan(ctx, choices)
				},
				EnableDNS: func(catalog.Plan, string) (func() error, error) {
					enables++
					return func() error { disables++; return nil }, nil
				},
			})
			begin(t, c, dnsRequest("browser", "google"))
			finish(t, c)
			begin(t, c, dnsRequest("browser", "quad9"))
			wait(t, entered)
			if s := c.Snapshot(); s.Busy != "dns" || s.DNS["ai"].Provider != "google" || c.Start(Request{Action: "dns-off"}) == nil {
				t.Fatalf("exposed partial plan or allowed concurrent change: %+v", s)
			}
			if action == "cancel" {
				begin(t, c, Request{Action: "cancel"})
			} else if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			s := finish(t, c)
			if s.Error != "" || enables != 1 ||
				action == "cancel" && (s.DNS["ai"].Provider != "google" || disables != 0) ||
				action == "close" && (len(s.DNS) != 0 || disables != 1) {
				t.Fatalf("%s: %+v, enabled %d disabled %d", action, s, enables, disables)
			}
		})
	}
}

func TestDNSPreviewDoesNotModifySystem(t *testing.T) {
	c, _ := setup(t, System{SelectDNS: dnsPlan, EnableDNS: func(p catalog.Plan, scope string) (func() error, error) {
		t.Error("test activated DNS")
		return nil, errors.New("unexpected activation")
	}})
	req := dnsRequest("windows", "google")
	req.Action = "dns-test"
	begin(t, c, req)
	if s := finish(t, c); s.DNS != nil || s.Preview["ai"].Provider != "google" || s.Error != "" {
		t.Fatal(s)
	}
}

func pingResults() []catalog.Result {
	var out []catalog.Result
	for _, provider := range dnsroute.Providers() {
		out = append(out, catalog.Result{Provider: provider, Total: 3})
	}
	return out
}

func TestDNSPingPreservesSessionAndPreview(t *testing.T) {
	results := pingResults()
	results[0].Passed, results[0].Ms = 3, 35
	results[2].Passed, results[2].Ms = 1, 23
	var changes int
	c, e := setup(t, System{
		Supported: true, SelectDNS: dnsPlan,
		EnableDNS: func(catalog.Plan, string) (func() error, error) {
			changes++
			return func() error { changes++; return nil }, nil
		},
		PingDNS: func(context.Context) ([]catalog.Result, error) { return results, nil },
	})
	startOriginal(t, c)
	begin(t, c, dnsRequest("windows", "google"))
	finish(t, c)
	begin(t, c, Request{Action: "dns-test", DNS: map[string]string{"ai": "quad9"}})
	before := finish(t, c)
	begin(t, c, Request{Action: "dns-ping"})
	s := finish(t, c)
	requireOriginal(t, s)
	if s.Error != "" || !strings.Contains(s.Message, fmt.Sprintf("2 из %d", len(results))) || !slices.Equal(s.Pings, results) {
		t.Fatal(s)
	}
	if changes != 1 || len(e.launches) != 1 || !e.last.running() || s.Scope != "windows" ||
		!maps.Equal(s.DNS, before.DNS) || !maps.Equal(s.Preview, before.Preview) || s.Preview["ai"].Provider != "quad9" {
		t.Fatalf("ping changed profile, DNS or preview: %+v", s)
	}
	raw, err := json.Marshal(s)
	if err != nil || !strings.Contains(string(raw), `"pings":[{"provider":"google","ms":35,"passed":3,"total":3}`) {
		t.Fatal(string(raw), err)
	}
}

func TestDNSPingOfflineAndCancel(t *testing.T) {
	started := make(chan struct{})
	attempt := 0
	c, _ := setup(t, System{PingDNS: func(ctx context.Context) ([]catalog.Result, error) {
		attempt++
		if attempt == 1 {
			return pingResults(), nil
		}
		close(started)
		<-ctx.Done()
		return nil, nil // A late success must not overwrite previous measurements.
	}})
	req := Request{Action: "dns-ping"}
	begin(t, c, req)
	before := finish(t, c)
	if before.Error != "" || !strings.Contains(before.Message, "не ответил") || !slices.Equal(before.Pings, pingResults()) {
		t.Fatal(before)
	}
	begin(t, c, req)
	wait(t, started)
	if s := c.Snapshot(); s.Busy != "dns-ping" || !slices.Equal(s.Pings, before.Pings) || c.Start(Request{Action: "dns-off"}) == nil {
		t.Fatal(s)
	}
	begin(t, c, Request{Action: "cancel"})
	if s := finish(t, c); s.Error != "" || s.Message != "Операция отменена" || !slices.Equal(s.Pings, before.Pings) {
		t.Fatal(s)
	}
}

func TestPortCheckRetainsActiveRulesAndClearsPreviousError(t *testing.T) {
	calls := 0
	c, _ := setup(t, System{Supported: true, SelectDNS: dnsPlan, EnableDNS: func(p catalog.Plan, scope string) (func() error, error) {
		return func() error { return nil }, nil
	}, CheckDNSPort: func() (string, error) {
		calls++
		if calls == 1 {
			return "", errors.New("temporary conflict")
		}
		return "::1", nil
	}})
	begin(t, c, dnsRequest("browser", "google"))
	finish(t, c)
	test := Request{Action: "dns-port"}
	begin(t, c, test)
	if s := finish(t, c); s.Error != "temporary conflict" || s.Scope != "browser" {
		t.Fatal(s)
	}
	begin(t, c, test)
	if s := finish(t, c); s.Error != "" || !strings.Contains(s.Message, "::1") || s.Scope != "browser" || s.DNS["ai"].Provider != "google" {
		t.Fatal(s)
	}
	begin(t, c, dnsRequest("windows", "google"))
	finish(t, c)
	begin(t, c, test)
	if s := finish(t, c); s.Scope != "windows" || s.Error != "" || calls != 2 || !strings.Contains(s.Message, "53") {
		t.Fatal(s, calls)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDNSChoiceGuard(t *testing.T) {
	for _, tc := range []struct {
		requested, primary, backup string
		extra                      bool
	}{
		{"auto", "geohide", "", false},
		{"google", "geohide", "", false},
		{"google", "google", "cloudflare", false},
		{"geohide", "geohide", "google", false},
		{"auto", "google", "", true},
	} {
		for _, action := range []string{"dns-test", "dns"} {
			c, _ := setup(t, System{
				SelectDNS: func(context.Context, map[string]string) (catalog.Plan, error) {
					p := catalog.Plan{"ai": {Provider: tc.primary, Backup: tc.backup, Passed: 5, Total: 5}}
					if tc.extra {
						p["games"] = p["ai"]
					}
					return p, nil
				},
				EnableDNS: func(catalog.Plan, string) (func() error, error) {
					t.Error("unexpected DNS activation")
					return func() error { return nil }, nil
				},
			})
			r := dnsRequest("browser", tc.requested)
			r.Action = action
			begin(t, c, r)
			if s := finish(t, c); s.Error == "" || s.DNS != nil || s.Preview != nil {
				t.Fatalf("%v %v %v", tc, action, s)
			}
		}
	}
}
