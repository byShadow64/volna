package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func networkRequest(scope string, categories ...string) Request {
	r := request("tune")
	r.Scope, r.Services = scope, []string{"youtube", "discord"}
	if scope == "browser" {
		r.Profile = "local"
	}
	r.DNS = make(map[string]string)
	for _, id := range categories {
		r.DNS[id] = "auto"
	}
	return r
}

func networkPlan(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
	p := make(catalog.Plan)
	for id, choice := range choices {
		// Match production. Only an automatic choice may have a standby.
		primary, backup := choice, ""
		if choice == "auto" {
			primary, backup = "cloudflare", "quad9"
		}
		p[id] = catalog.Result{Provider: primary, Backup: backup, Passed: catalog.OptimizeTotal(ctx, id), Total: catalog.OptimizeTotal(ctx, id), Ms: 14}
	}
	return p, nil
}

func TestNetworkTuneJointSuccess(t *testing.T) {
	for _, scope := range []string{"browser", "windows"} {
		t.Run(scope, func(t *testing.T) {
			r := networkRequest(scope, "ai", "chat", "video", "dev", "games")
			want, _ := networkPlan(catalog.WithServices(t.Context(), r.Services), r.DNS)
			generated := profiles.SmartBrowser
			if scope == "windows" {
				generated = profiles.SmartSystem
			}
			var e *engine
			var active catalog.Plan
			var passes []int
			var saved []profiles.Selection
			c, e := setup(t, System{
				Supported: scope == "windows", OptimizeDNS: networkPlan,
				EnableDNS: func(p catalog.Plan, target string) (func() error, error) {
					if target != scope || !maps.Equal(p, want) || len(passes) != 1 {
						t.Errorf("unexpected activation: %s %v after %v", target, p, passes)
					}
					active = maps.Clone(p)
					return func() error { active = nil; return nil }, nil
				},
				Probe: func(_ context.Context, services []string, rounds int) probe.Report {
					passes = append(passes, rounds)
					if len(services) != 2 || !slices.Contains(services, "youtube") || !slices.Contains(services, "discord") {
						t.Errorf("unexpected services: %v", services)
					}
					if len(passes) == 1 {
						return paired(rounds, 350, 380)
					}
					if !maps.Equal(active, want) {
						t.Errorf("candidate DNS missing on pass %d", len(passes))
					}
					if id := current(e); id == r.Profile || id == generated {
						return paired(rounds, 100, 110)
					}
					return paired(rounds, 260, 280)
				},
				Remember: func(p profiles.Selection) error { saved = append(saved, p); return nil },
			})
			begin(t, c, r)
			s := finish(t, c)
			if s.Error != "" || s.Best != generated || s.Active == nil || s.Active.Profile != generated ||
				s.Plan == nil || len(saved) != 1 || saved[0].Profile != generated || s.Scope != scope ||
				!maps.Equal(s.DNS, want) || !maps.Equal(active, want) {
				t.Fatalf("joint result: %+v, saved=%v, DNS=%v", s, saved, active)
			}
			if len(passes) != len(s.Measurements)+1 || len(passes) < 4 || passes[0] != 3 || passes[1] != 3 ||
				s.Measurements[0].Profile != Direct || s.Measurements[0].MedianMs != 270 ||
				!slices.Equal(passes[len(passes)-2:], []int{5, 5}) {
				t.Fatalf("unexpected DNS checks, baseline or verification: %v and %v", passes, s.Measurements)
			}
			begin(t, c, request("stop"))
			if s := finish(t, c); s.Error != "" || s.Active != nil || s.DNS != nil || active != nil || e.last.running() {
				t.Fatalf("incomplete cleanup: %+v", s)
			}
		})
	}
}

func TestNetworkTuneKeepsExistingDNS(t *testing.T) {
	optimizations, activations, probes := 0, 0, 0
	missing := map[string]string{"dev": "auto", "games": "auto"}
	c, _ := setup(t, System{
		Supported: true, SelectDNS: dnsPlan,
		OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
			optimizations++
			if !maps.Equal(choices, missing) {
				t.Errorf("got %v, want only %v", choices, missing)
			}
			return networkPlan(ctx, choices)
		},
		EnableDNS: func(p catalog.Plan, scope string) (func() error, error) {
			activations++
			if scope != "browser" || p["ai"].Provider != "google" {
				t.Errorf("manual DNS changed: %s %v", scope, p)
			}
			return func() error { return nil }, nil
		},
		Probe: func(_ context.Context, _ []string, rounds int) probe.Report {
			probes++
			return paired(rounds, 110, 120)
		},
	})
	begin(t, c, dnsRequest("browser", "google"))
	old := finish(t, c).DNS
	want, _ := networkPlan(t.Context(), missing)
	want["ai"] = old["ai"]
	for i := 1; i <= 2; i++ {
		begin(t, c, networkRequest("browser", "ai", "dev", "games"))
		s := finish(t, c)
		if s.Error != "" || s.Active != nil || s.Plan != nil || !maps.Equal(s.DNS, want) || len(old) != 1 ||
			optimizations != 1 || activations != 2 || probes != i*(len(profiles.BrowserOptions)+1) {
			t.Fatalf("pass %d: %+v, optimizations=%d activations=%d probes=%d", i, s, optimizations, activations, probes)
		}
	}
	// A browser-only rule must never be promoted to system-wide DNS.
	begin(t, c, networkRequest("windows", "video"))
	s := finish(t, c)
	if s.Error != "" || s.Scope != "browser" || !maps.Equal(s.DNS, want) ||
		optimizations != 1 || activations != 2 || len(s.Measurements) == 0 {
		t.Fatalf("cross-scope tuning: %+v, optimizations=%d activations=%d", s, optimizations, activations)
	}
}

func TestNetworkTuneDNSFallback(t *testing.T) {
	for _, failure := range []string{"lookup", "empty", "partial", "one-pass", "install"} {
		t.Run(failure, func(t *testing.T) {
			var e *engine
			installs := 0
			c, e := setup(t, System{
				OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
					switch failure {
					case "lookup":
						return nil, errors.New("DNS unavailable")
					case "empty":
						return catalog.Plan{}, nil
					case "one-pass":
						return catalog.Plan{"dev": {Provider: "google", Passed: 2, Total: 2, Ms: 12}}, nil
					case "partial":
						return catalog.Plan{"dev": {Provider: "google", Passed: 1, Total: 2, Ms: 12}}, nil
					}
					return networkPlan(ctx, choices)
				},
				EnableDNS: func(catalog.Plan, string) (func() error, error) {
					installs++
					return nil, errors.New("cannot install DNS")
				},
				Probe: func(_ context.Context, _ []string, rounds int) probe.Report {
					if current(e) == Direct {
						return paired(rounds, 0, 0)
					}
					return paired(rounds, 120, 110)
				},
			})
			begin(t, c, networkRequest("browser", "dev"))
			s := finish(t, c)
			wantInstalls := 0
			if failure == "install" {
				wantInstalls = 1
			}
			if s.Error != "" || s.DNS != nil || s.Scope != "" || s.Best != profiles.SmartBrowser ||
				!strings.Contains(s.Message, "DNS") || installs != wantInstalls {
				t.Fatalf("profile fallback: %+v, installs=%d", s, installs)
			}
		})
	}
}

func TestNetworkTuneHTTPSRegression(t *testing.T) {
	var active catalog.Plan
	var trialChecks int
	c, _ := setup(t, System{
		Supported: true, SelectDNS: dnsPlan, OptimizeDNS: networkPlan,
		EnableDNS: func(p catalog.Plan, scope string) (func() error, error) {
			if active != nil || scope != "windows" {
				t.Errorf("overlapping or incorrect Windows lease: %v, %s", active, scope)
			}
			active = maps.Clone(p)
			return func() error { active = nil; return nil }, nil
		},
		Probe: func(_ context.Context, _ []string, rounds int) probe.Report {
			if active["chat"].Provider != "" {
				trialChecks++
				// Faster video must not hide that chat stopped working.
				return paired(rounds, 70, 0)
			}
			return paired(rounds, 250, 190)
		},
	})
	begin(t, c, dnsRequest("windows", "google"))
	before := maps.Clone(finish(t, c).DNS)
	begin(t, c, networkRequest("windows", "chat", "video"))
	s := finish(t, c)
	if s.Error != "" || trialChecks != 1 || s.Scope != "windows" || !maps.Equal(active, before) ||
		!maps.Equal(s.DNS, before) || len(s.Measurements) == 0 || !strings.Contains(s.Message, "DNS") {
		t.Fatalf("unsafe DNS retained or profile search skipped: %+v, active=%v trials=%d", s, active, trialChecks)
	}
}

func TestNetworkTuneRollback(t *testing.T) {
	for _, mode := range []string{"cancel DNS", "cancel profile", "profile error", "close"} {
		t.Run(mode, func(t *testing.T) {
			entered := make(chan struct{})
			var e *engine
			var active catalog.Plan
			var applied []catalog.Plan
			c, e := setup(t, System{
				Supported: true, SelectDNS: dnsPlan,
				OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
					if mode == "cancel DNS" {
						close(entered)
						<-ctx.Done()
					}
					// Even a successful but late result must not replace the old plan.
					return networkPlan(ctx, choices)
				},
				EnableDNS: func(p catalog.Plan, scope string) (func() error, error) {
					if active != nil || scope != "windows" {
						t.Errorf("overlapping or incorrect lease: %v, %s", active, scope)
					}
					active = maps.Clone(p)
					applied = append(applied, active)
					return func() error { active = nil; return nil }, nil
				},
				Probe: func(ctx context.Context, _ []string, rounds int) probe.Report {
					if current(e) == "split" {
						if active["dev"].Provider != "cloudflare" {
							t.Error("profile test did not use temporary DNS")
						}
						if mode == "profile error" {
							return probe.Report{}
						}
						close(entered)
						<-ctx.Done()
					}
					return paired(rounds, 110, 120)
				},
			})
			startOriginal(t, c)
			begin(t, c, dnsRequest("windows", "google"))
			before := maps.Clone(finish(t, c).DNS)
			begin(t, c, networkRequest("windows", "dev"))
			if mode != "profile error" {
				wait(t, entered)
				if mode == "close" {
					if err := c.Close(); err != nil {
						t.Fatal(err)
					}
				} else {
					begin(t, c, Request{Action: "cancel"})
				}
			}
			s := finish(t, c)
			if (s.Error != "") != (mode == "profile error") || s.Plan != nil || s.Best != "" {
				t.Fatalf("unexpected result: %+v", s)
			}
			if mode == "close" {
				if s.DNS != nil || s.Scope != "" || active != nil || len(applied) != 2 || s.Active != nil ||
					e.last.running() || !slices.Equal(e.launches, []string{"reverse", "split"}) {
					t.Fatalf("restored during shutdown: %+v, DNS=%v launches=%v", s, applied, e.launches)
				}
				return
			}
			requireOriginal(t, s)
			if s.Scope != "windows" || !maps.Equal(s.DNS, before) || !maps.Equal(active, before) ||
				!e.last.running() || mode == "cancel DNS" && len(applied) != 1 {
				t.Fatalf("lost initial configuration: %+v, DNS=%v", s, applied)
			}
		})
	}
}

func TestNetworkTuneFailedWindowsInstall(t *testing.T) {
	for _, restoreFails := range []bool{false, true} {
		var active catalog.Plan
		installs, probes := 0, 0
		c, _ := setup(t, System{
			Supported: true, SelectDNS: dnsPlan, OptimizeDNS: networkPlan,
			EnableDNS: func(p catalog.Plan, _ string) (func() error, error) {
				installs++
				if active != nil {
					t.Error("existing Windows lease was not released")
				}
				if p["games"].Provider != "" {
					return nil, errors.New("install failed")
				}
				if installs > 1 && restoreFails {
					return nil, errors.New("restore failed")
				}
				active = maps.Clone(p)
				return func() error { active = nil; return nil }, nil
			},
			Probe: func(_ context.Context, _ []string, rounds int) probe.Report {
				probes++
				return paired(rounds, 110, 120)
			},
		})
		begin(t, c, dnsRequest("windows", "google"))
		before := maps.Clone(finish(t, c).DNS)
		begin(t, c, networkRequest("windows", "games"))
		s := finish(t, c)
		if restoreFails {
			if probes != 0 || !strings.Contains(s.Error, "install failed") || !strings.Contains(s.Error, "restore failed") ||
				s.Scope != "" || s.DNS != nil || active != nil {
				t.Fatalf("lost rollback error: %+v, probes=%d", s, probes)
			}
		} else if probes == 0 || s.Error != "" || !strings.Contains(s.Message, "DNS") ||
			!maps.Equal(active, before) || !maps.Equal(s.DNS, before) || s.Scope != "windows" || installs != 3 {
			t.Fatalf("failed to restore and continue: %+v, probes=%d installs=%d", s, probes, installs)
		}
	}
}

func TestNetworkTuneRejectsInvalidScope(t *testing.T) {
	sys := dnsSystem(func() error { return nil })
	sys.OptimizeDNS = networkPlan
	c, _ := setup(t, sys)
	startOriginal(t, c)
	for _, pair := range [][2]string{{"browser", "split"}, {"windows", "local"}, {"other", "local"}, {"", "split"}} {
		r := networkRequest(pair[0], "dev")
		r.Profile = pair[1]
		if c.Start(r) == nil {
			t.Fatalf("accepted invalid combination %v", pair)
		}
		requireOriginal(t, c.Snapshot())
	}
	sys.Supported = false
	limited, _ := setup(t, sys)
	if limited.Start(networkRequest("windows", "ai")) == nil {
		t.Fatal("enabled system tuning without administrator rights")
	}
}

func TestFreshDNSChecksWithoutReplacingTheLease(t *testing.T) {
	for _, scope := range []string{"browser", "windows"} {
		t.Run(scope, func(t *testing.T) {
			r := networkRequest(scope, "chat")
			r.Full = true
			installs, calls := 0, 0
			c, _ := setup(t, System{
				Supported: scope == "windows",
				OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
					calls++
					if calls == 1 {
						// A previous 4/4 check without the selected CDN
						// does not validate the current 6/6 requirement.
						return networkPlan(context.Background(), choices)
					}
					return networkPlan(ctx, choices)
				},
				EnableDNS: func(p catalog.Plan, target string) (func() error, error) {
					installs++
					if target != scope || p["chat"].Total != 6 {
						t.Errorf("wrong scope or incomplete proof: %s %v", target, p)
					}
					return func() error { return nil }, nil
				},
				Probe: func(_ context.Context, _ []string, n int) probe.Report { return paired(n, 110, 120) },
			})
			begin(t, c, r)
			if s := finish(t, c); s.Error != "" || len(s.DNS) != 0 || installs != 0 {
				t.Fatalf("incomplete DNS accepted: %+v", s)
			}
			begin(t, c, r)
			prior := finish(t, c)
			if prior.Error != "" || prior.DNS["chat"].Total != 6 || installs != 1 {
				t.Fatal(prior, installs)
			}
			r.Symptoms = map[string]string{"discord": "voice"}
			begin(t, c, r)
			current := finish(t, c)
			if current.Error != "" || current.DNS["chat"].Total != 8 || current.DNS["chat"].Passed != 8 ||
				prior.DNS["chat"].Total != 6 || installs != 1 || calls != 3 {
				t.Fatal(current, prior, installs, calls)
			}
		})
	}
}
