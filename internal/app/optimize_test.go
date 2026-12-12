package app

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

// A zero means all attempts to this service failed.
func paired(rounds, youtube, discord int) probe.Report {
	r := probe.Report{Total: 2}
	for _, target := range []struct {
		service, host string
		ms            int
	}{
		{"youtube", "www.youtube.com", youtube},
		{"discord", "discord.com", discord},
	} {
		row := probe.Result{Service: target.service, Host: target.host, Attempts: rounds, OK: target.ms > 0, Ms: target.ms}
		if row.OK {
			r.Passed++
			r.MedianMs += row.Ms
			row.Successes = rounds
			row.TailMs = row.Ms + 10
		}
		r.Results = append(r.Results, row)
	}
	if r.Passed > 0 {
		r.MedianMs /= r.Passed
	}
	return r
}

func current(e *engine) string {
	if e.last.running() {
		return e.launches[len(e.launches)-1]
	}
	return Direct
}

func TestTuneSavesOnlyVerifiedCombination(t *testing.T) {
	for _, tc := range []struct {
		name, profile, generated, youtube, discord string
		proxy, saveFails                           bool
	}{
		{"system", "split", profiles.SmartSystem, "split", "reverse", false, false},
		{"browser", "local", profiles.SmartBrowser, "local", "secure", false, false},
		{"browser and direct", "local", profiles.SmartBrowser, "local", Direct, true, false},
		{"failed persistence", "local", profiles.SmartBrowser, "local", "secure", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := profiles.Selection{Profile: tc.generated, Services: []string{"youtube", "discord"}, Routes: map[string]string{"youtube": tc.youtube, "discord": tc.discord}}
			var c *Controller
			var e *engine
			var saved []profiles.Selection
			var passes []int
			var verified, again bool
			c, e = setup(t, System{
				Supported: tc.generated == profiles.SmartSystem, Proxy: tc.proxy,
				Remember: func(sel profiles.Selection) error {
					if !verified {
						t.Error("saved before final joint test")
					}
					saved = append(saved, sel)
					if tc.saveFails {
						return errors.New("disk full")
					}
					return nil
				},
				Probe: func(_ context.Context, services []string, rounds int) probe.Report {
					if !slices.Equal(services, want.Services) {
						t.Errorf("services: %v", services)
					}
					passes = append(passes, rounds)
					if again {
						return paired(rounds, 0, 0)
					}
					if current(e) == tc.generated {
						verified = rounds == 5
						return paired(rounds, 120, 180)
					}
					yt, dc := 0, 0
					if current(e) == tc.youtube {
						yt = 120
					}
					if current(e) == tc.discord {
						dc = 180
					}
					return paired(rounds, yt, dc)
				},
			})
			e.onLaunch = func(_ context.Context, sel profiles.Selection) error {
				if sel.Generated() && !reflect.DeepEqual(sel, want) {
					t.Errorf("wrong combination launched: %+v", sel)
				}
				if tc.proxy && sel.Profile == "secure" {
					t.Error("secure resolver with HTTPS_PROXY")
				}
				return sel.Validate()
			}
			req := Request{Action: "tune", Selection: profiles.Selection{Profile: tc.profile, Services: want.Services}}
			begin(t, c, req)
			s := finish(t, c)
			if s.Error != "" || s.Best != tc.generated || !reflect.DeepEqual(s.Plan, &want) || !reflect.DeepEqual(s.Active, &want) ||
				!reflect.DeepEqual(saved, []profiles.Selection{want}) || !e.last.running() {
				t.Fatalf("plan %+v, active %+v, saved %+v, state %+v", s.Plan, s.Active, saved, s)
			}
			if strings.Contains(s.Message, "не удалось") != tc.saveFails {
				t.Fatalf("wrong save status: %q", s.Message)
			}
			wantPasses := []int{3, 3, 3, 5, 5}
			if tc.generated == profiles.SmartSystem {
				wantPasses = []int{3, 3, 3, 3, 5, 5}
			} else if tc.proxy {
				wantPasses = []int{3, 3, 5, 5}
			}
			if !slices.Equal(passes, wantPasses) || len(s.Measurements) != len(passes) {
				t.Fatalf("rounds %v, measurements %v", passes, s.Measurements)
			}
			// A second scan with no working hosts must preserve the existing
			// generated routes without writing any trial selection.
			again = true
			begin(t, c, req)
			s = finish(t, c)
			if s.Error != "" || !reflect.DeepEqual(s.Active, &want) || len(saved) != 1 || !e.last.running() ||
				s.Plan != nil || s.Best != "" {
				t.Fatalf("lost previous combination: %+v", s)
			}
		})
	}
}

func TestTuneRequiresImprovementOverBothBaselines(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		fresh, previous          int
		reversed, noGain, accept bool
	}{
		{"previous equally good", 0, 115, false, false, false},
		{"same services reordered", 0, 115, true, false, false},
		{"direct recovered", 120, 0, false, false, false},
		{"joint gain", 0, 0, false, false, true},
		{"no screening gain", 120, 120, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c *Controller
			var e *engine
			var saved []profiles.Selection
			var checks []string
			c, e = setup(t, System{
				Remember: func(s profiles.Selection) error { saved = append(saved, s); return nil },
				Probe: func(_ context.Context, _ []string, rounds int) probe.Report {
					id := current(e)
					yt := 120
					if rounds == 3 {
						if id == Direct && !tc.noGain {
							yt = 0
						}
					} else {
						checks = append(checks, id)
						switch id {
						case Direct:
							yt = tc.fresh
						case "secure":
							yt = tc.previous
						}
					}
					return paired(rounds, yt, 100)
				},
			})
			old := profiles.Selection{Profile: "secure", Services: []string{"youtube", "discord"}}
			if tc.reversed {
				old.Services = []string{"discord", "youtube"}
			}
			begin(t, c, Request{Action: "start", Selection: old})
			finish(t, c)
			begin(t, c, Request{Action: "tune", Selection: profiles.Selection{Profile: "local", Services: []string{"youtube", "discord"}}})
			s := finish(t, c)
			if s.Error != "" || !e.last.running() {
				t.Fatalf("tuning: %+v", s)
			}
			if tc.noGain && len(checks) != 0 || !tc.noGain && !slices.Equal(checks, []string{Direct, old.Profile, profiles.SmartBrowser}) {
				t.Fatalf("verification order: %v", checks)
			}
			if tc.accept {
				if len(saved) != 2 || !saved[1].Generated() || !reflect.DeepEqual(s.Active, &saved[1]) {
					t.Fatalf("missed improvement: %+v", s)
				}
			} else if !reflect.DeepEqual(saved, []profiles.Selection{old}) || !reflect.DeepEqual(s.Active, &old) || s.Plan != nil || s.Best != "" {
				t.Fatalf("unverified change: saved %+v, state %+v", saved, s)
			}
		})
	}
}

func TestTuneRollback(t *testing.T) {
	for _, mode := range []string{"cancel", "exit", "launch failure", "failed preflight"} {
		t.Run(mode, func(t *testing.T) {
			var c *Controller
			var e *engine
			saves := 0
			testingPlan := make(chan struct{})
			c, e = setup(t, System{
				Supported: true,
				Preflight: func() error {
					if mode == "failed preflight" {
						return errors.New("offline")
					}
					return nil
				},
				Remember: func(profiles.Selection) error { saves++; return nil },
				Probe: func(ctx context.Context, _ []string, rounds int) probe.Report {
					switch current(e) {
					case "split":
						return sample(120, 130)
					case profiles.SmartSystem:
						if rounds != 5 {
							t.Errorf("bad verification rounds: %d", rounds)
						}
						if mode == "cancel" {
							close(testingPlan)
							<-ctx.Done()
						} else if mode == "exit" {
							e.last.exitErr = errors.New("crash")
							close(e.last.done)
						}
						return sample(120, 130)
					}
					return sample(0, 0)
				},
			})
			e.onLaunch = func(_ context.Context, s profiles.Selection) error {
				if s.Generated() && mode == "launch failure" {
					return errors.New("startup failure")
				}
				return nil
			}
			startOriginal(t, c)
			begin(t, c, request("tune"))
			if mode == "cancel" {
				wait(t, testingPlan)
				begin(t, c, request("cancel"))
			}
			s := finish(t, c)
			requireOriginal(t, s)
			if (s.Error == "") != (mode == "cancel") || saves != 1 || s.Plan != nil || s.Best != "" || !e.last.running() {
				t.Fatalf("rollback: %+v, saves %d", s, saves)
			}
		})
	}
}
