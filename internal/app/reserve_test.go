package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestStandbyRepair(t *testing.T) {
	for _, scenario := range []string{"confirmed", "slow", "missed", "bad joint", "old recovered", "network changed", "different key", "no evidence", "policy", "expired", "direct", "mixed", "launch error", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			r := rememberedRequest()
			if scenario == "mixed" {
				r.Profile = "split"
			}
			var live profiles.Selection
			var e *engine
			var screens []string
			primary, spare := "local", "secure"
			if scenario == "mixed" {
				primary, spare = "split", "reverse"
			}
			var degraded, abort bool
			var controller *Controller
			controller, e = setup(t, System{Supported: true, Probe: func(_ context.Context, services []string, n int) probe.Report {
				yRoute, dRoute := Direct, Direct
				if current(e) != Direct {
					yRoute, dRoute = live.Route("youtube"), live.Route("discord")
					if degraded && n == 3 && len(services) == 1 {
						if dRoute != primary || services[0] != "youtube" {
							t.Errorf("disrupted healthy route: %+v", live)
						}
						screens = append(screens, yRoute)
					}
				}
				y := map[string]int{primary: 80, spare: 130, "combined": 220}[yRoute]
				d := map[string]int{primary: 90, spare: 190, "combined": 115}[dRoute]
				if scenario == "direct" {
					switch yRoute {
					case Direct:
						y = 450
					case spare:
						y = 0
					}
				}
				if degraded {
					if yRoute == primary {
						y = 0
						if scenario == "slow" {
							y = 430
						}
						if scenario == "old recovered" && n == 5 {
							y = 80
						}
					}
					if yRoute == spare {
						switch scenario {
						case "missed":
							y = 0
						case "bad joint":
							if n == 5 {
								d = 0
							}
						case "cancel":
							abort = true
							if err := controller.Start(Request{Action: "cancel"}); err != nil {
								t.Error(err)
							}
						}
					}
					if scenario == "mixed" && dRoute == primary {
						d = 0
					}
				}
				report := selectedSamples(n, y, d, services)
				if degraded && scenario == "policy" && yRoute == primary {
					report.Results[0].Problem = "challenge"
				}
				return report
			}})
			c := controller
			e.onLaunch = func(_ context.Context, s profiles.Selection) error {
				live = s
				if degraded && scenario == "launch error" && s.Route("youtube") == spare {
					return errors.New("unavailable")
				}
				return nil
			}
			begin(t, c, r)
			first := finish(t, c)
			want := map[string]string{"youtube": spare, "discord": spare}
			switch scenario {
			case "mixed":
				want["discord"] = "combined"
			case "direct":
				want["youtube"] = Direct
			}
			if !first.AutoManaged || first.Active == nil || first.Active.Route("youtube") != primary ||
				!maps.Equal(first.Reserves, want) || first.ReserveUsed {
				t.Fatalf("standby selection: %+v", first)
			}
			first.Reserves["youtube"] = "unknown"
			begin(t, c, r)
			if s := finish(t, c); !s.QuickCheck || !maps.Equal(s.Reserves, want) {
				t.Fatalf("lost or mutated standby during quick check: %+v", s)
			}
			degraded = true
			check := Request{Action: "check", Selection: r.Selection, Network: r.Network}
			for i := 0; i < 3 && scenario != "no evidence"; i++ {
				begin(t, c, check)
				if s := finish(t, c); s.Error != "" || !maps.Equal(s.Reserves, want) || s.ReserveUsed {
					t.Fatalf("standby changed during check: %+v", s)
				}
			}
			switch scenario {
			case "network changed":
				r.Network = new(*r.Network + 1)
			case "different key":
				r.NetworkKey = signature("different network")
			case "expired":
				c.reserve.at = time.Now().Add(-standbyLifetime)
			}
			prev := len(e.launches)
			r.Repair = true
			begin(t, c, r)
			s := finish(t, c)
			if !s.AutoManaged || s.Active == nil || s.Error != "" && scenario != "launch error" {
				t.Fatalf("lost session: %+v", s)
			}
			used := scenario == "confirmed" || scenario == "slow" || scenario == "direct" || scenario == "mixed"
			if s.ReserveUsed != used {
				t.Fatalf("unexpected promotion: %+v, screens %v", s, screens)
			}
			if scenario == "mixed" {
				if !maps.Equal(s.Active.Routes, want) || len(s.Reserves) != 0 || len(e.launches)-prev != 3 {
					t.Fatalf("mixed standby: %+v %+v", s.Active, e.launches)
				}
				return
			}
			if s.Active.Route("discord") != primary {
				t.Fatal("repair changed the working service")
			}
			switch scenario {
			case "confirmed", "slow", "direct":
				if s.Active.Route("youtube") != want["youtube"] || len(s.Reserves) != 1 || s.Reserves["discord"] != spare {
					t.Fatalf("incorrect promotion: %+v", s)
				}
				if scenario != "direct" && !slices.Equal(screens, []string{spare}) {
					t.Fatalf("unnecessary trial: %v", screens)
				}
				if !slices.EqualFunc(s.Measurements, []string{Direct, "verify-direct", "verify-previous", profiles.SmartBrowser},
					func(m Measurement, id string) bool { return m.Profile == id }) {
					t.Fatalf("missing controls: %+v", s.Measurements)
				}
			case "no evidence", "network changed":
				if !s.QuickCheck || len(e.launches) != prev || len(screens) != 0 {
					t.Fatalf("unverified repair: %v", screens)
				}
			case "different key", "expired":
				if !slices.Equal(screens, []string{primary, spare}) {
					t.Fatalf("stale reserve used: %v", screens)
				}
			case "policy":
				if !s.QuickCheck || len(e.launches) != prev {
					t.Fatalf("interrupted a challenge: %+v", s)
				}
			case "cancel", "launch error":
				if s.Active.Route("youtube") != primary || s.Reserves != nil || (scenario == "cancel" && !abort) ||
					(scenario == "launch error" && s.Error == "") {
					t.Fatalf("rollback failed: %+v", s)
				}
			default:
				if s.Active.Route("youtube") != primary || !slices.Equal(screens, []string{spare, primary, spare}) {
					t.Fatalf("failed standby did not resume comparison: %+v, %v", s, screens)
				}
			}
		})
	}
}

func TestStandbyDirectRecovery(t *testing.T) {
	for _, original := range []string{"local", Direct} {
		t.Run(original, func(t *testing.T) {
			r := rememberedRequest()
			var e *engine
			bad := false
			c, e := setup(t, System{Probe: func(_ context.Context, services []string, n int) probe.Report {
				ms := 75
				if current(e) == Direct && original == "local" {
					ms = 390
				}
				if bad && (current(e) == Direct) == (original == Direct) {
					ms = 0
				}
				if current(e) == "secure" {
					ms = 0
				}
				return selectedSamples(n, ms, ms, services)
			}})
			begin(t, c, r)
			start := finish(t, c)
			if (start.Active == nil) != (original == Direct) || len(start.Reserves) != 2 {
				t.Fatalf("missing standby: %+v", start)
			}
			bad = true
			backgroundPair(t, c, &r)
			r.Repair = true
			begin(t, c, r)
			s := finish(t, c)
			if !s.AutoManaged || !s.ReserveUsed || len(s.Reserves) != 0 || (s.Active != nil) != (original == Direct) {
				t.Fatalf("full repair failed: %+v", s)
			}
		})
	}
}

func TestStandbyBindings(t *testing.T) {
	r := rememberedRequest()
	now := time.Now()
	measurements := []Measurement{{Direct, paired(3, 100, 100)}, {"local", paired(3, 100, 100)}, {"secure", paired(3, 90, 90)}}
	measurements[2].Results[0].Successes--
	measurements[2].Results[1].PolicyInterrupted = true
	c := &Controller{state: State{AutoManaged: true, Measurements: measurements}}
	c.finishReserveLocked(r, true, now)
	if c.reserve == nil || c.state.Reserves["youtube"] != "local" || c.state.Reserves["discord"] != "local" {
		t.Fatalf("an unreliable result was promoted: %v", c.state.Reserves)
	}
	for _, request := range []Request{{Action: "forget-networks"}, {Action: "start"}, {Action: "dns"}, {Action: "dns-off"}, {Action: "stop"},
		{Action: "tune", Selection: r.Selection}, {Action: "check", Network: new(1)},
		{Action: "tune", NetworkKey: r.NetworkKey, Network: r.Network, Selection: r.Selection, Symptoms: map[string]string{"discord": "video"}}} {
		c.finishReserveLocked(r, true, now)
		c.beginReserveLocked(request)
		if c.reserve != nil || c.state.Reserves != nil {
			t.Fatalf("stale reserve: %+v", request)
		}
	}
	c.finishReserveLocked(r, true, now)
	c.beginReserveLocked(Request{Action: "dns-port"})
	if c.reserve == nil {
		t.Fatal("status read cleared standby")
	}
	c.reserve.checked = now
	c.state.DNS = catalog.Plan{"video": {Provider: "google"}}
	if c.standbyPlan(r.Selection, nil, &tuneTrial{current: &measurements[0].Report, repair: []string{"youtube"}, repairRoutes: []string{"youtube"}}, now) != nil {
		t.Fatal("reused old DNS evidence")
	}
	c.expireReserveLocked(now.Add(standbyLifetime))
	if c.reserve != nil {
		t.Fatal("never expired")
	}
}

func TestStandbyRanking(t *testing.T) {
	r := rememberedRequest()
	primary := profiles.Selection{Profile: "local", Services: r.Services}
	state := State{Active: &primary, Best: profiles.SmartBrowser, Measurements: []Measurement{
		{Direct, paired(3, 70, 120)}, {"local", paired(3, 50, 50)}, {"secure", paired(3, 220, 180)},
		{"verify-direct", paired(5, 0, 115)}, {profiles.SmartBrowser, paired(5, 55, 55)},
	}}
	if got := rankStandby(r, state); !maps.Equal(got, map[string]string{"youtube": "secure", "discord": Direct}) {
		t.Fatalf("ignored later direct failures or discarded usable slower spare: %v", got)
	}
	state.Measurements[2].Results[0].Host = "wrong-host"
	if got := rankStandby(r, state); len(got) != 1 || got["discord"] != Direct {
		t.Fatalf("accepted a different endpoint: %v", got)
	}
	state.Best = ""
	if got := rankStandby(r, state); len(got) != 0 {
		t.Fatalf("advertised a rejected joint trial: %v", got)
	}
}

func TestStandbyIsolatesAIRoutes(t *testing.T) {
	r := rememberedRequest()
	r.Services = append(r.Services, "ai")
	now := time.Now()
	primary := profiles.Selection{Profile: profiles.SmartBrowser, Services: r.Services,
		Routes: map[string]string{"youtube": Direct, "discord": "local", "ai": "local"}}
	c := &Controller{state: State{Active: &primary, AutoManaged: true, Best: profiles.SmartBrowser, Measurements: []Measurement{
		{Direct, threeServices(3, 50, 0, 0)}, {"secure", threeServices(3, 45, 50, 80)},
		{profiles.SmartBrowser, threeServices(5, 50, 30, 40)},
	}}}
	c.finishReserveLocked(r, true, now)
	c.state.Measurements = []Measurement{{profiles.SmartBrowser, threeServices(1, 50, 30, 40)}}
	c.state.Measurements[0].Results[5] = probe.Result{Service: "ai", Host: "claude.ai", Problem: "timeout", Attempts: 1}
	c.state.Measurements[0].Passed--
	c.finishReserveLocked(Request{Action: "check", Network: r.Network}, true, now)
	repair := func() *profiles.Selection {
		sample := threeServices(3, 50, 30, 40)
		sample.Results[5] = probe.Result{Service: "ai", Host: "claude.ai", Problem: "timeout", Attempts: 3}
		sample.Passed--
		return c.standbyPlan(r.Selection, &primary, &tuneTrial{current: &sample, repair: []string{"ai"}, repairRoutes: []string{"ai-claude"}}, now)
	}
	plan := repair()
	if plan == nil || plan.Validate() != nil || !slices.Equal(changedRoutes(*plan, &primary), []string{"ai-claude"}) || plan.Route("ai-claude") != "secure" {
		t.Fatalf("affected healthy AI routes: %+v", plan)
	}
	for _, issue := range []string{"policy", "stale", "transient", "unconfirmed sibling", "missing", "recovered"} {
		sample := threeServices(3, 50, 30, 40)
		timestamp := now
		if issue != "recovered" {
			sample.Results[5] = probe.Result{Service: "ai", Host: "claude.ai", Problem: "timeout", Attempts: 3}
			sample.Passed--
		}
		switch issue {
		case "policy":
			sample.Results[4].PolicyInterrupted = true
		case "stale":
			timestamp = now.Add(slowWindow + time.Second)
		case "unconfirmed sibling":
			// A single missed reply for ChatGPT was never confirmed twice.
			c.reserve.failed[healthTarget{"ai", "chatgpt.com"}] = true
			sample.Results[4].Successes--
		case "transient":
			sample.Results[4].Successes--
		case "missing":
			delete(c.state.Reserves, "ai-claude")
		}
		if plan := c.standbyPlan(r.Selection, &primary, &tuneTrial{current: &sample, repair: []string{"ai"}, repairRoutes: []string{"ai-claude"}}, timestamp); plan != nil {
			t.Fatalf("%s allowed shortcut: %+v", issue, plan)
		}
	}
}

func TestStandbyScreenFailure(t *testing.T) {
	for _, issue := range []string{"preflight", "wrong mode", "engine stopped", "cannot stop", "invalid plan"} {
		t.Run(issue, func(t *testing.T) {
			r := rememberedRequest()
			now := time.Now()
			var e *engine
			c, e := setup(t, System{
				Preflight: func() error {
					if issue == "preflight" {
						return errors.New("conflict")
					}
					return nil
				},
				Probe: func(_ context.Context, services []string, n int) probe.Report {
					if current(e) == Direct {
						return selectedSamples(n, 0, 50, services)
					}
					switch issue {
					case "cannot stop":
						e.last.stopErr = errors.New("stop failed")
					case "engine stopped":
						close(e.last.done)
					}
					return selectedSamples(n, 60, 50, services)
				},
			})
			if issue == "invalid plan" {
				bad := profiles.Selection{Profile: profiles.SmartBrowser, Services: r.Services, Routes: map[string]string{"youtube": "split"}}
				if ok, _, err := c.verifyPlan(t.Context(), bad, nil, &tuneTrial{}, paired(3, 0, 50), false, true); ok || err == nil || len(e.launches) != 0 {
					t.Fatal("started an invalid joint profile")
				}
				return
			}
			c.reserve = &standby{at: now, checked: now, failed: map[healthTarget]bool{{"youtube", "www.youtube.com"}: true}}
			c.state.Reserves = map[string]string{"youtube": "secure"}
			if issue == "wrong mode" {
				c.state.Reserves["youtube"] = "reverse"
			}
			before := paired(3, 0, 50)
			trial := &tuneTrial{current: &before, repair: []string{"youtube"}, repairRoutes: []string{"youtube"}}
			ok, _, err := c.tryStandby(t.Context(), r.Selection, nil, trial)
			if e.last != nil {
				e.last.stopErr = nil
			}
			if err == nil || ok || c.state.ReserveUsed {
				t.Fatalf("continued after failed screen: %+v %v", c.state, err)
			}
		})
	}
}

func TestStandbyRejectsPartialJointAndPolicy(t *testing.T) {
	plan := profiles.Selection{Profile: profiles.SmartBrowser, Services: []string{"youtube", "discord"}, Routes: map[string]string{"youtube": "secure", "discord": Direct}}
	before, old, control, joint := paired(3, 0, 90), paired(5, 0, 90), paired(5, 0, 90), paired(5, 50, 90)
	trial := &tuneTrial{current: &before}
	confirm := func() bool { return confirmStandby(plan, []string{"youtube"}, trial, &old, joint, before, control) }
	if !confirm() {
		t.Fatal("rejected reliable recovery")
	}
	joint.Results[0].Successes--
	if confirm() {
		t.Fatal("promoted a route with packet loss")
	}
	joint.Results[0].Successes++
	old.Results[0].Problem = "challenge"
	if confirm() {
		t.Fatal("overrode a service challenge")
	}
}

func TestCancelledDirectRecoveryCannotCommit(t *testing.T) {
	c := &Controller{state: State{Busy: "tune"}, canRecover: true}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	trial := new(tuneTrial)
	ok, _, err := c.commitDirect(ctx, paired(5, 65, 110), trial)
	if ok || !errors.Is(err, context.Canceled) || !c.canRecover || c.state.Busy != "tune" || c.state.Best != "" || trial.proven != nil {
		t.Fatalf("cancelled recovery replaced the old route: %+v", c.state)
	}
}
