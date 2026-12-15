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

func selectedSamples(n, y, d int, services []string) probe.Report {
	report := paired(n, y, d)
	if len(services) == 1 {
		report.Results = slices.DeleteFunc(report.Results, func(row probe.Result) bool { return row.Service != services[0] })
		report.Total, report.Passed = 1, 0
		if report.Results[0].OK {
			report.Passed = 1
		}
		report.MedianMs = report.Results[0].Ms
	}
	return report
}

func TestRepairBoundariesAndManualOverride(t *testing.T) {
	c, e := setup(t, System{Probe: func(_ context.Context, s []string, n int) probe.Report { return paired(n, 150, 190) }})
	r := rememberedRequest()
	for _, bad := range []Request{
		{Action: "tune", Selection: r.Selection, Repair: true},
		{Action: "tune", Selection: r.Selection, NetworkKey: "my home"},
		{Action: "tune", Selection: r.Selection, NetworkKey: strings.Repeat("X", 64)},
		{Action: "tune", Selection: r.Selection, Symptoms: map[string]string{"discord": "unknown"}},
		{Action: "tune", Selection: r.Selection, Symptoms: map[string]string{"ai": "app"}},
	} {
		if err := c.Start(bad); err == nil {
			t.Fatalf("invalid request accepted: %+v", bad)
		}
	}
	begin(t, c, r)
	if !finish(t, c).AutoManaged {
		t.Fatal("no direct auto session")
	}
	for _, bad := range []Request{
		{Action: "start", Selection: r.Selection, Repair: true},
		{Action: "tune", Selection: profiles.Selection{Profile: "local", Services: []string{"youtube", "discord", "ai"}}, Repair: true},
		{Action: "tune", Selection: profiles.Selection{Profile: "split", Services: r.Services}, Repair: true},
	} {
		if err := c.Start(bad); err == nil {
			t.Fatalf("unauthorized repair: %+v", bad)
		}
	}
	manual := Request{Action: "start", Selection: r.Selection}
	begin(t, c, manual)
	if s := finish(t, c); s.AutoManaged || s.Active == nil || s.AutoScope != "" {
		t.Fatalf("manual start: %+v", s)
	}
	launches := len(e.launches)
	r.Repair = true
	if err := c.Start(r); err == nil || len(e.launches) != launches {
		t.Fatal("manual session modified")
	}
	r.Repair = false
	begin(t, c, r)
	if s := finish(t, c); s.AutoManaged || s.Active == nil || s.Active.Profile != "local" {
		t.Fatalf("restored manual was promoted: %+v", s)
	}
}

func TestRepairOnlyFailedService(t *testing.T) {
	for _, mode := range []string{"direct", "partial", "switch", "unstable"} {
		t.Run(mode, func(t *testing.T) {
			r := rememberedRequest()
			var e *engine
			repair := false
			screened := 0
			var launched profiles.Selection
			c, e := setup(t, System{Probe: func(_ context.Context, services []string, n int) probe.Report {
				y, d := 110, 150
				if current(e) == Direct {
					if !repair || mode == "switch" {
						y = 550
					}
					if mode != "direct" && mode != "unstable" {
						d = 540
					}
				} else if repair {
					if len(services) == 1 {
						screened++
						if services[0] != "youtube" || n != 3 || ((mode == "partial" || mode == "switch") && launched.Route("discord") != "local") {
							t.Errorf("wrong repair scope %v, %d, %+v", services, n, launched)
						}
					}
					switch launched.Route("youtube") {
					case "local":
						y = 0
					case "secure":
						if mode != "switch" {
							y = 600
						}
					}
				}
				if repair && n == 5 && mode == "unstable" && current(e) == profiles.SmartBrowser {
					y = 110
				}
				return selectedSamples(n, y, d, services)
			}})
			e.onLaunch = func(_ context.Context, s profiles.Selection) error { launched = s; return nil }
			begin(t, c, r)
			first := finish(t, c)
			if first.Active == nil || !first.AutoManaged || first.Active.Route("youtube") != "local" {
				t.Fatalf("first: %+v", first)
			}
			repair = true
			// Exercise full service screening without a standby shortcut.
			c.clearReserveLocked()
			r.Repair = true
			backgroundPair(t, c, &r)
			begin(t, c, r)
			s := finish(t, c)
			if s.Error != "" || !s.AutoManaged || screened != len(profiles.BrowserOptions) {
				t.Fatalf("targeted repair, %d passes: %+v", screened, s)
			}
			switch mode {
			case "direct":
				if s.Active != nil || s.Best != Direct || e.last.running() {
					t.Fatalf("expected direct recovery: %+v", s)
				}
			case "partial":
				if s.Active == nil || s.Active.Route("discord") != "local" || s.Active.Route("youtube") != Direct {
					t.Fatalf("partial fallback: %+v", s)
				}
			case "switch":
				if s.Active == nil || s.Active.Route("discord") != "local" || s.Active.Route("youtube") != "secure" {
					t.Fatalf("failed targeted switch: %+v", s)
				}
			case "unstable":
				if s.Active == nil || s.Active.Route("youtube") != "local" {
					t.Fatalf("discarded recovering profile: %+v", s)
				}
			}
		})
	}
}

func TestRepairOnlyAutoDNS(t *testing.T) {
	r := networkRequest("browser", "chat", "video")
	r.NetworkKey, r.Network = signature("first"), new(int)
	r.DNS["chat"] = "cloudflare"
	var active catalog.Plan
	calls := 0
	c, _ := setup(t, System{
		EnableDNS: func(p catalog.Plan, _ string) (func() error, error) {
			active = p
			return func() error { active = nil; return nil }, nil
		},
		OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
			calls++
			p, err := networkPlan(ctx, choices)
			if calls == 2 {
				if !maps.Equal(choices, map[string]string{"video": "auto"}) {
					t.Errorf("manual DNS not pinned: %v", choices)
				}
				q := p["video"]
				q.Provider = "google"
				p["video"] = q
			}
			return p, err
		},
		Probe: func(_ context.Context, sv []string, n int) probe.Report {
			if r.Repair && active["video"].Provider != "google" {
				return selectedSamples(n, 0, 120, sv)
			}
			return selectedSamples(n, 90, 120, sv)
		},
	})
	begin(t, c, r)
	if s := finish(t, c); !s.AutoManaged || !slices.Equal(s.AutoDNS, []string{"video"}) || len(s.DNS) != 2 {
		t.Fatalf("initial DNS: %+v", s)
	}
	r.Repair = true
	r.NetworkKey = signature("new")
	// The repair message cannot inject a different DNS scope or provider.
	r.DNS = map[string]string{"video": "quad9", "chat": "auto", "ai": "auto"}
	r.Scope = "windows"
	backgroundPair(t, c, &r)
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || calls != 2 || active["chat"].Provider != "cloudflare" || active["video"].Provider != "google" || s.Scope != "browser" {
		t.Fatalf("repair: %+v", s)
	}
	begin(t, c, Request{Action: "dns-off"})
	if s := finish(t, c); len(s.AutoDNS) != 0 || len(s.DNS) != 0 || active != nil || !s.AutoManaged {
		t.Fatalf("disable DNS: %+v", s)
	}
	r.NetworkKey = signature("third")
	backgroundPair(t, c, &r)
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || calls != 2 || active != nil {
		t.Fatalf("DNS re-enabled: %+v", s)
	}
}

func TestRepairSkipsUnappliedManualDNS(t *testing.T) {
	for _, tc := range []struct {
		provider string
		mixed    bool
	}{
		{"geohide", false},
		{"google", true}, // Automatic eligibility does not override an explicit choice.
	} {
		t.Run(tc.provider, func(t *testing.T) {
			r := networkRequest("browser", "chat")
			r.DNS["chat"] = tc.provider
			if tc.mixed {
				r.DNS["video"] = "auto"
			}
			var active catalog.Plan
			var calls int
			c, _ := setup(t, System{
				OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
					calls++
					p, err := networkPlan(ctx, choices)
					if !r.Repair {
						// The named provider failed its initial DNS trials.
						delete(p, "chat")
					} else if !maps.Equal(choices, map[string]string{"video": "auto"}) {
						t.Errorf("background DNS trial included a manual choice: %v", choices)
					}
					return p, err
				},
				EnableDNS: func(p catalog.Plan, _ string) (func() error, error) {
					active = p
					return func() error { active = nil; return nil }, nil
				},
				Probe: func(_ context.Context, services []string, n int) probe.Report {
					if r.Repair && active["chat"].Provider == "" {
						return selectedSamples(n, 0, 0, services)
					}
					return selectedSamples(n, 100, 110, services)
				},
			})
			begin(t, c, r)
			first := finish(t, c)
			if first.Error != "" || !first.AutoManaged || first.DNS["chat"].Provider != "" ||
				r.DNS["chat"] != tc.provider {
				t.Fatalf("unexpected foreground selection: %+v, request %v", first, r.DNS)
			}
			r.Repair = true
			backgroundPair(t, c, &r)
			begin(t, c, r)
			s := finish(t, c)
			wantCalls := 1
			if tc.mixed {
				wantCalls++
			}
			if s.Error != "" || calls != wantCalls || !maps.Equal(s.DNS, first.DNS) || !maps.Equal(active, first.DNS) {
				t.Fatalf("background DNS changed: calls=%d, active=%v, error=%q", calls, active, s.Error)
			}
		})
	}
}

func TestTunePreparesEngineOnlyForExplicitSystemTune(t *testing.T) {
	for _, mode := range []string{"ok", "unsupported", "cancel", "not-ready", "failure"} {
		t.Run(mode, func(t *testing.T) {
			ready := false
			started := make(chan struct{})
			c, e := setup(t, System{
				Supported: mode != "unsupported",
				Ready:     func() bool { return ready },
				Install: func(ctx context.Context, progress func(string)) error {
					close(started)
					switch mode {
					case "ok":
						ready = true
					case "failure":
						return errors.New("install failed")
					case "cancel":
						<-ctx.Done()
						return ctx.Err()
					}
					return nil
				},
				Probe: func(_ context.Context, sv []string, n int) probe.Report { return paired(n, 100, 150) },
			})
			r := rememberedRequest()
			r.Profile = "split"
			if mode == "unsupported" {
				if err := c.Start(r); err == nil {
					t.Fatal("attempted to install without permission")
				}
				return
			}
			begin(t, c, r)
			wait(t, started)
			if mode == "cancel" {
				begin(t, c, Request{Action: "cancel"})
			}
			s := finish(t, c)
			if mode == "ok" {
				if s.Error != "" || !s.Ready || !s.AutoManaged || s.AutoScope != "windows" || len(e.launches) == 0 {
					t.Fatalf("first tune: %+v", s)
				}
			} else if s.AutoManaged || len(e.launches) != 0 || s.Ready || (s.Error == "") != (mode == "cancel") {
				t.Fatalf("failed preparation: %+v", s)
			}
		})
	}
}

func TestRepairLeavesRecoveredAndPolicyFailuresAlone(t *testing.T) {
	for _, problem := range []string{"", "region", "http", "tls", "challenge"} {
		t.Run("problem="+problem, func(t *testing.T) {
			r := rememberedRequest()
			var e *engine
			c, e := setup(t, System{Probe: func(_ context.Context, sv []string, n int) probe.Report {
				y := 85
				if current(e) == Direct {
					y = 460
				}
				if r.Repair && problem != "" {
					report := paired(n, 0, 85)
					report.Results[0].Problem = problem
					return report
				}
				return paired(n, y, 85)
			}})
			begin(t, c, r)
			if s := finish(t, c); s.Active == nil || !s.AutoManaged {
				t.Fatalf("first: %+v", s)
			}
			initial := e.last
			r.Repair, r.Full = true, true
			begin(t, c, r)
			if s := finish(t, c); s.Error != "" || !s.QuickCheck || initial != e.last || !initial.running() {
				t.Fatalf("connection disturbed: %+v", s)
			}
		})
	}
}
