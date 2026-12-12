package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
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
	if s = finish(t, c); s.Active != nil || s.DNS["ai"].Provider != "google" {
		t.Fatalf("stopping the profile changed DNS: %+v", s)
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
