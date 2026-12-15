package app

import (
	"context"
	"slices"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestRepairAfterDNSRechecksRemainingRoutes(t *testing.T) {
	for _, scope := range []string{"browser", "windows"} {
		for _, scenario := range []string{"running", "direct", "partial", "new failure", "control fails"} {
			t.Run(scope+"/"+scenario, func(t *testing.T) {
				r := networkRequest(scope, "video", "chat")
				r.Network = new(1)
				var e *engine
				var active catalog.Plan
				var passes int
				var screens [][]string
				var launched profiles.Selection
				c, e := setup(t, System{Supported: true, OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
					if !r.Repair {
						return catalog.Plan{}, nil
					}
					if choices["video"] != "auto" {
						t.Error("wrong DNS scope")
					}
					return networkPlan(ctx, choices)
				}, EnableDNS: func(p catalog.Plan, _ string) (func() error, error) {
					active = p
					return func() error { active = nil; return nil }, nil
				}, Probe: func(_ context.Context, s []string, n int) probe.Report {
					y, d := 110, 120
					if current(e) == Direct && scenario != "direct" {
						y = 550
					}
					if r.Repair {
						if n == 3 {
							passes++
						}
						if active == nil {
							y = 0
							if scenario == "partial" {
								d = 0
							}
						} else {
							if scenario == "partial" && (current(e) == Direct || launched.Route("discord") == Direct) {
								d = 0
							}
							if scenario == "new failure" {
								d = 0
							}
							if scenario == "control fails" {
								return probe.Report{}
							}
							if current(e) != Direct && n == 3 && passes > 2 {
								screens = append(screens, slices.Clone(s))
							}
						}
					}
					return selectedSamples(n, y, d, s)
				}})
				e.onLaunch = func(_ context.Context, s profiles.Selection) error { launched = s; return nil }
				begin(t, c, r)
				initial := finish(t, c)
				if initial.Error != "" || !initial.AutoManaged || (initial.Active == nil) != (scenario == "direct") {
					t.Fatalf("initial setup: %q %+v", initial.Error, initial.Active)
				}
				prev := e.last
				count := len(e.launches)
				r.Repair = true
				backgroundPair(t, c, &r)
				begin(t, c, r)
				got := finish(t, c)
				if scenario == "control fails" {
					if got.Error == "" || active != nil || len(got.DNS) != 0 || e.last != prev || !prev.running() {
						t.Fatal("failed DNS control was committed or interrupted the profile")
					}
					return
				}
				if got.Error != "" || !got.AutoManaged {
					t.Fatalf("repair failed: %s", got.Error)
				}
				if scenario == "new failure" {
					if active != nil || len(got.DNS) > 0 {
						t.Fatal("retained harmful DNS")
					}
					return
				}
				if active == nil || got.DNS["video"].Provider != "cloudflare" {
					t.Fatal("lost the restored DNS")
				}
				if scenario == "partial" {
					if len(screens) == 0 || slices.ContainsFunc(screens, func(s []string) bool { return !slices.Equal(s, []string{"discord"}) }) {
						t.Fatalf("retested a recovered route: %v", screens)
					}
					if got.Active == nil || got.Active.Route("youtube") != initial.Active.Route("youtube") || got.Active.Route("discord") == Direct {
						t.Fatalf("incorrect final route %+v", got.Active)
					}
					return
				}
				if !got.QuickCheck || passes != 2 || got.Active != initial.Active || e.last != prev || len(e.launches) != count || got.Active != nil && !prev.running() {
					t.Fatalf("unnecessary interruption after DNS restored connectivity: quick=%t probes=%d launches=%d", got.QuickCheck, passes, len(e.launches)-count)
				}
				if len(got.Measurements) != 1 || got.Measurements[0].Passed != 2 || got.Impact == nil || got.Impact.Restored != 1 || !got.Impact.DNSChanged || !got.Impact.Repair || got.Impact.RoutesChanged || c.recent == nil {
					t.Fatalf("incorrect evidence: %+v", got.Impact)
				}
				begin(t, c, Request{Action: "stop"})
				if s := finish(t, c); s.Error != "" || len(s.DNS) != 0 || active != nil || s.AutoManaged {
					t.Fatal("DNS or session survived stop")
				}
			})
		}
	}
}
