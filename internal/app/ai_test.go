package app

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

// All endpoints of each selected service participate in all passes.
func threeServices(rounds, video, chat, ai int) probe.Report {
	var report probe.Report
	var times []int
	for _, site := range []struct {
		id, host string
		ms       int
	}{
		{"youtube", "www.youtube.com", video}, {"youtube", "i.ytimg.com", video},
		{"discord", "discord.com", chat}, {"discord", "cdn.discordapp.com", chat},
		{"ai", "chatgpt.com", ai}, {"ai", "claude.ai", ai},
		{"ai", "gemini.google.com", ai}, {"ai", "aistudio.google.com", ai}, {"ai", "www.perplexity.ai", ai},
	} {
		row := probe.Result{Service: site.id, Host: site.host, Attempts: rounds, OK: site.ms > 0}
		if row.OK {
			row.Successes, row.Ms, row.TailMs = rounds, site.ms, site.ms+10
			times = append(times, site.ms)
		}
		report.Results = append(report.Results, row)
	}
	report.Total, report.Passed = len(report.Results), len(times)
	if report.Passed > 0 {
		slices.Sort(times)
		report.MedianMs = (times[(len(times)-1)/2] + times[len(times)/2]) / 2
	}
	return report
}

func TestTuneAndCheckThreeServices(t *testing.T) {
	for _, tc := range []struct{ profile, smart, video, ai string }{
		{"local", profiles.SmartBrowser, "local", "secure"},
		{"split", profiles.SmartSystem, "split", "combined"},
	} {
		t.Run(tc.smart, func(t *testing.T) {
			req := Request{Action: "tune", Selection: profiles.Selection{Profile: tc.profile, Services: []string{"ai", "discord", "youtube"}}}
			want := map[string]string{"youtube": tc.video, "discord": Direct, "ai": tc.ai}
			var e *engine
			var saved []profiles.Selection
			var passes []int
			c, e := setup(t, System{
				Supported: tc.smart == profiles.SmartSystem,
				Remember:  func(s profiles.Selection) error { saved = append(saved, s); return nil },
				Probe: func(_ context.Context, services []string, rounds int) probe.Report {
					if !slices.Equal(services, req.Services) {
						t.Errorf("selected services changed: %v", services)
					}
					passes = append(passes, rounds)
					switch current(e) {
					case tc.video:
						return threeServices(rounds, 100, 120, 0)
					case tc.ai:
						return threeServices(rounds, 0, 120, 115)
					case tc.smart:
						return threeServices(rounds, 100, 120, 115)
					default:
						return threeServices(rounds, 0, 120, 0)
					}
				},
			})
			begin(t, c, req)
			s := finish(t, c)
			if s.Error != "" || s.Best != tc.smart || s.Active == nil || !maps.Equal(s.Active.Routes, want) ||
				len(saved) != 1 || !maps.Equal(saved[0].Routes, want) || !slices.Equal(saved[0].Services, req.Services) {
				t.Fatalf("active=%v saved=%v error=%s", s.Active, saved, s.Error)
			}
			if len(passes) != 3+len(profiles.For(tc.profile)) || !slices.Equal(passes[len(passes)-2:], []int{5, 5}) {
				t.Fatalf("unexpected screening/verification passes %v", passes)
			}
			// A check follows the active selection even if the UI has a pending edit.
			begin(t, c, request("check"))
			s = finish(t, c)
			if s.Error != "" || len(s.Measurements) != 1 || s.Measurements[0].Passed != 9 ||
				!slices.Equal(s.Tested, req.Services) || passes[len(passes)-1] != 1 {
				t.Fatalf("incomplete active profile check: %+v", s)
			}
		})
	}
}

func TestAIHTTPSProxyGuard(t *testing.T) {
	c, e := setup(t, System{Proxy: true})
	for _, sel := range []profiles.Selection{
		{Profile: "secure", Services: []string{"ai"}},
		{Profile: profiles.SmartBrowser, Services: []string{"youtube", "discord", "ai"},
			Routes: map[string]string{"youtube": "local", "discord": Direct, "ai": "secure"}},
		{Profile: profiles.SmartBrowser, Services: []string{"ai"}, Routes: map[string]string{"ai": Direct, "ai-gemini": "secure"}},
	} {
		err := c.Start(Request{Action: "start", Selection: sel})
		if err == nil || !strings.Contains(err.Error(), "HTTPS_PROXY") || len(e.launches) != 0 {
			t.Fatalf("secure AI route was not rejected before launch: %v", err)
		}
	}
	begin(t, c, Request{Action: "start", Selection: profiles.Selection{Profile: "local", Services: []string{"ai"}}})
	if s := finish(t, c); s.Error != "" || s.Active == nil || s.Active.Route("ai") != "local" {
		t.Fatalf("ordinary AI route rejected: %+v", s)
	}
}

func TestNetworkTuneAIRegression(t *testing.T) {
	for _, scope := range []string{"browser", "windows"} {
		t.Run(scope, func(t *testing.T) {
			req := networkRequest(scope, "ai")
			req.Services = append(req.Services, "ai")
			var enabled bool
			var probes, trial int
			c, _ := setup(t, System{
				Supported: scope == "windows", OptimizeDNS: networkPlan,
				EnableDNS: func(p catalog.Plan, target string) (func() error, error) {
					if probes != 1 || target != scope || p["ai"].Provider == "" {
						t.Errorf("missing baseline or AI route: %d %v %s", probes, p, target)
					}
					enabled = true
					return func() error { enabled = false; return nil }, nil
				},
				Probe: func(_ context.Context, services []string, rounds int) probe.Report {
					probes++
					if !slices.Equal(services, req.Services) || rounds != 3 {
						t.Errorf("wrong probe %v x%d", services, rounds)
					}
					if enabled {
						trial++
						return threeServices(rounds, 50, 50, 0)
					}
					return threeServices(rounds, 220, 220, 220)
				},
			})
			begin(t, c, req)
			s := finish(t, c)
			if s.Error != "" || trial != 1 || enabled || len(s.DNS) != 0 || s.Active != nil || probes != len(s.Measurements)+2 {
				t.Fatalf("failed to restore after AI regression: %v trials=%d probes=%d", s, trial, probes)
			}
		})
	}
}

func TestNetworkTuneAIBaseline(t *testing.T) {
	for _, tc := range []struct {
		name                string
		original, includeAI bool
		extra               int
	}{
		{"unselected", false, false, 0}, // No HTTPS probes for an unselected service.
		{"direct", false, true, 1},      // The second DNS probe is the direct baseline.
		{"active", true, true, 2},       // A running profile cannot provide a direct baseline.
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := networkRequest("windows", "ai")
			if tc.includeAI {
				req.Services = append(req.Services, "ai")
			}
			var e *engine
			var probes, checks int
			c, e := setup(t, System{
				Supported: true, OptimizeDNS: networkPlan,
				EnableDNS: func(catalog.Plan, string) (func() error, error) {
					return func() error { return nil }, nil
				},
				Preflight: func() error {
					checks++
					if current(e) != Direct || probes != tc.extra {
						t.Errorf("preflight saw %s after %d probes", current(e), probes)
					}
					return nil
				},
				Probe: func(_ context.Context, services []string, rounds int) probe.Report {
					probes++
					if !slices.Equal(req.Services, services) || rounds != 3 {
						t.Errorf("unexpected probe %v x%d", services, rounds)
					}
					if !tc.includeAI {
						return paired(rounds, 120, 120)
					}
					if tc.original && probes <= 2 {
						if current(e) != "reverse" {
							t.Errorf("original stopped before DNS checks")
						}
						return threeServices(rounds, 200, 200, 200)
					}
					return threeServices(rounds, 120, 120, 120)
				},
			})
			if tc.original {
				startOriginal(t, c)
			}
			begin(t, c, req)
			s := finish(t, c)
			if tc.original {
				requireOriginal(t, s)
			}
			if s.Error != "" || s.DNS["ai"].Provider == "" || checks != 1 || probes != len(s.Measurements)+tc.extra ||
				len(s.Measurements) != len(profiles.Options)+1 || s.Measurements[0].Profile != Direct || s.Measurements[0].MedianMs != 120 {
				t.Fatalf("preflight=%d probes=%d state=%+v", checks, probes, s)
			}
		})
	}
}

func TestIndependentAIRoutes(t *testing.T) {
	for _, tc := range []struct{ name, profile, smart, claude, gemini string }{
		{"browser", "local", profiles.SmartBrowser, "local", "secure"},
		{"system", "split", profiles.SmartSystem, "split", "combined"},
	} {
		for _, scenario := range []string{"mixed", "unrelated improvement", "incomplete", "unchanged"} {
			t.Run(tc.name+"/"+scenario, func(t *testing.T) {
				req := Request{Action: "tune", Selection: profiles.Selection{Profile: tc.profile, Services: []string{"ai"}}}
				var e *engine
				c, e := setup(t, System{Supported: tc.smart == profiles.SmartSystem, Probe: func(_ context.Context, _ []string, n int) probe.Report {
					report := threeServices(n, 0, 0, 0)
					report.Results = report.Results[4:]
					report.Total = len(report.Results)
					mode := current(e)
					for i := range report.Results {
						r := &report.Results[i]
						good := r.Host == "aistudio.google.com" || r.Host == "www.perplexity.ai" ||
							(r.Host == "claude.ai" && (mode == tc.claude || mode == tc.smart)) ||
							(r.Host == "gemini.google.com" && (mode == tc.gemini || mode == tc.smart))
						if mode == tc.smart && scenario == "unrelated improvement" {
							good = i == 0 || i > 2
						}
						if scenario == "unchanged" {
							good = i == 1 && mode == tc.claude
						}
						if good {
							report.Passed++
							r.Ms, r.TailMs, r.Successes, r.OK = 90, 100, n, true
						}
					}
					if mode == tc.smart && scenario == "incomplete" {
						report.Results = report.Results[1:]
						report.Total--
					}
					return report
				}})
				if scenario == "unchanged" {
					begin(t, c, Request{Action: "start", Selection: profiles.Selection{Profile: tc.claude, Services: []string{"ai"}}})
					finish(t, c)
				}
				begin(t, c, req)
				s := finish(t, c)
				switch scenario {
				case "mixed":
					want := map[string]string{"ai": Direct, "ai-claude": tc.claude, "ai-gemini": tc.gemini}
					if s.Error != "" || s.Active == nil || s.Active.Profile != tc.smart || !maps.Equal(s.Active.Routes, want) {
						t.Fatalf("expected %v, got %+v (%s)", want, s.Active, s.Error)
					}
					for _, m := range s.Measurements {
						for _, row := range m.Results {
							if row.Service != "ai" {
								t.Fatalf("internal key leaked into report: %v", row)
							}
						}
					}
				case "unchanged":
					if s.Error != "" || s.Active == nil || s.Active.Profile != tc.claude {
						t.Fatalf("lost initial route: %+v %v", s.Active, s.Error)
					}
				case "incomplete":
					if s.Error == "" || s.Active != nil {
						t.Fatalf("accepted partial check: %+v", s)
					}
				default:
					if s.Error != "" || s.Active != nil || s.Plan != nil {
						t.Fatalf("accepted gain on unchanged site: %+v", s)
					}
				}
			})
		}
	}
}

// Select All groups the five AI sites under "ai". A repair must not try
// another profile on the other four, even when there is no standby.
func TestGroupedAIRepairKeepsHealthySites(t *testing.T) {
	for _, mode := range []string{"local", "split"} {
		for _, target := range []string{"ai-claude", "ai"} {
			for _, problem := range []string{"timeout", "slow"} {
				t.Run(mode+"/"+target+"/"+problem, func(t *testing.T) {
					r := Request{Action: "tune", Selection: profiles.Selection{Profile: mode, Services: []string{"ai"}}, Network: new(int)}
					var e *engine
					var live profiles.Selection
					var failing bool
					var touched []string
					c, e := setup(t, System{Supported: mode == "split", Probe: func(_ context.Context, s []string, n int) probe.Report {
						report := threeServices(n, 0, 0, 100)
						report.Results = report.Results[4:]
						report.Total = len(report.Results)
						for i, row := range report.Results {
							id := profiles.AIRoute(row.Host)
							route := Direct
							if current(e) != Direct {
								route = live.Route(id)
							}
							if failing && route == Direct && id == target {
								if problem == "timeout" {
									report.Results[i] = probe.Result{Service: "ai", Host: row.Host, Problem: "timeout", Attempts: n}
									report.Passed--
								} else {
									report.Results[i].Ms, report.Results[i].TailMs = 480, 490
								}
							}
							if failing && route != Direct && id != target {
								report.Results[i].Ms, report.Results[i].TailMs = 25, 35
							}
						}
						return report
					}})
					e.onLaunch = func(_ context.Context, sel profiles.Selection) error {
						live = sel
						if failing {
							for _, id := range profiles.RouteIDs(r.Services) {
								if id != target && sel.Route(id) != Direct {
									touched = append(touched, id)
								}
							}
						}
						return sel.Validate()
					}
					begin(t, c, r)
					if s := finish(t, c); s.Error != "" || s.Active != nil || !s.AutoManaged {
						t.Fatalf("initial setup: %q", s.Error)
					}
					failing = true
					backgroundPair(t, c, &r)
					if problem == "slow" {
						backgroundCheck(t, c, &r)
					}
					c.clearReserveLocked()
					r.Repair = true
					begin(t, c, r)
					s := finish(t, c)
					if s.Error != "" || s.Active == nil || s.Active.Route(target) == Direct || len(touched) > 0 {
						t.Fatalf("repair %s: touched=%v active=%+v error=%q", target, touched, s.Active, s.Error)
					}
				})
			}
		}
	}
}

func TestRepairTrialRetainsActiveSiblings(t *testing.T) {
	services := []string{"youtube", "ai", "discord"}
	original := profiles.Selection{Profile: profiles.SmartBrowser, Services: services,
		Routes: map[string]string{"youtube": "local", "ai": "secure", "ai-gemini": Direct, "discord": "local"}}
	trial := tuneTrial{repair: []string{"ai", "youtube"}, repairRoutes: []string{"ai-claude", "youtube"}}
	candidate := trial.trialSelection("secure", services, &original)
	if err := candidate.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := changedRoutes(candidate, &original); !slices.Equal(got, []string{"youtube"}) {
		t.Fatalf("already optimal AI route changed: %v", got)
	}
	trial.repairRoutes = []string{"ai", "ai-gemini", "youtube"}
	candidate = trial.trialSelection("local", services, &original)
	if err := candidate.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := changedRoutes(candidate, &original); !slices.Equal(got, []string{"ai", "ai-gemini"}) {
		t.Fatalf("changed other AI routes: %v", got)
	}
}
