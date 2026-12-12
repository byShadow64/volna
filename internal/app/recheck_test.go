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

func TestQuickTuneLeavesVerifiedSessionIntact(t *testing.T) {
	for _, scope := range []string{"browser", "windows"} {
		t.Run(scope, func(t *testing.T) {
			req := networkRequest(scope, "ai", "chat", "video", "dev", "games")
			req.Network = new(int)
			req.Services = append(req.Services, "ai")
			var c *Controller
			var e *engine
			var attempts, saved, searches, installs, stops int
			var waiting chan struct{}
			c, e = setup(t, System{
				Supported: scope == "windows",
				OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
					searches++
					return networkPlan(ctx, choices)
				},
				EnableDNS: func(catalog.Plan, string) (func() error, error) {
					installs++
					return func() error { stops++; return nil }, nil
				},
				Remember: func(profiles.Selection) error { saved++; return nil },
				Probe: func(ctx context.Context, _ []string, n int) probe.Report {
					if waiting != nil {
						close(waiting)
						<-ctx.Done()
					}
					attempts += 9 * n
					switch current(e) {
					case req.Profile, profiles.SmartBrowser, profiles.SmartSystem:
						return threeServices(n, 100, 100, 100)
					default:
						return threeServices(n, 270, 270, 270)
					}
				},
			})
			begin(t, c, req)
			first := finish(t, c)
			if first.Error != "" || first.Active == nil || !first.Active.Generated() || first.QuickCheck ||
				first.Plan == nil || !sameSelection(*first.Active, *first.Plan) || c.recent == nil {
				t.Fatalf("full setup failed: %+v", first)
			}
			process := e.last
			full := attempts
			at := c.recent.at
			// WPF drops active categories on the next call and selects the
			// generated profile. Neither is a network or DNS policy change.
			again := Request{Action: "tune", Selection: *first.Active, Network: new(int)}
			again.Services = []string{"ai", "discord", "youtube"}
			begin(t, c, again)
			out := finish(t, c)
			if !out.QuickCheck || out.Error != "" || out.Active != first.Active || e.last != process || !process.running() ||
				out.Best != "" || out.Plan != nil || c.recent.at != at || !maps.Equal(out.DNS, first.DNS) ||
				out.Scope != scope || searches != 1 || installs != 1 || stops != 0 || saved != 1 || attempts-full != 27 ||
				len(out.Measurements) != 1 || out.Measurements[0].Profile != out.Active.Profile ||
				!slices.Equal(out.Tested, again.Services) {
				t.Fatalf("session disturbed: %+v", out)
			}
			t.Logf("%d HTTPS requests during full setup, %d on repeat; no additional DNS selection, save or restart", full, attempts-full)
			waiting = make(chan struct{})
			begin(t, c, again)
			wait(t, waiting)
			begin(t, c, Request{Action: "cancel"})
			out = finish(t, c)
			if out.QuickCheck || out.Message != "Операция отменена" || len(out.Measurements) != 0 || e.last != process || !process.running() ||
				stops != 0 || c.recent != nil {
				t.Fatalf("cancel changed active session: %+v", out)
			}
		})
	}
}

func TestQuickTuneExclusions(t *testing.T) {
	for _, reason := range []string{"same", "network", "unknown", "shift", "services", "scope", "dns", "expired", "stop", "loss", "slower", "drift", "failed DNS"} {
		t.Run(reason, func(t *testing.T) {
			req := networkRequest("browser", "chat", "video")
			req.Network = new(int)
			var searches, passes int
			ms := 100
			failed := false
			c, e := setup(t, System{Supported: true, OptimizeDNS: func(context.Context, map[string]string) (catalog.Plan, error) {
				searches++
				if reason == "failed DNS" {
					return nil, errors.New("offline")
				}
				return catalog.Plan{}, nil
			}, EnableDNS: func(catalog.Plan, string) (func() error, error) { t.Error("unexpected install"); return nil, nil },
				Probe: func(_ context.Context, services []string, n int) probe.Report {
					passes++
					if len(services) == 3 {
						return threeServices(n, ms, ms, ms)
					}
					r := paired(n, ms, ms)
					if failed {
						r.Results[0].Successes--
					}
					return r
				}})
			run := func() State {
				begin(t, c, req)
				out := finish(t, c)
				if out.Error != "" || out.Active != nil {
					t.Fatalf("unexpected setup: %+v", out)
				}
				return out
			}
			run()
			if passes != 3 || searches != 1 || len(e.launches) != 2 {
				t.Fatal("missing initial direct and browser checks")
			}
			switch reason {
			case "network":
				(*req.Network)++
			case "unknown":
				req.Network = nil
			case "shift":
				req.Full = true
			case "services":
				req.Services = append(req.Services, "ai")
			case "scope":
				req.Profile, req.Scope = "split", "windows"
			case "dns":
				req.DNS["chat"] = "google"
			case "expired":
				c.recent.at = time.Now().Add(-recheckWindow)
			case "stop":
				begin(t, c, Request{Action: "stop"})
				finish(t, c)
			case "loss":
				failed = true
			case "slower":
				ms = 250
			case "drift":
				ms = 130
				if out := run(); !out.QuickCheck {
					t.Fatal("ordinary variation triggered a rescan")
				}
				ms = 160
			}
			out := run()
			if reason == "same" {
				if !out.QuickCheck || searches != 1 || len(e.launches) != 2 || passes != 4 || out.Measurements[0].Profile != Direct {
					t.Fatalf("direct path not retained: %+v", out)
				}
			} else if out.QuickCheck || searches != 2 || len(e.launches) < 4 {
				t.Fatalf("missed full scan for %s: %+v", reason, out)
			}
		})
	}
}

func TestTunePreservesEarlyWorkingService(t *testing.T) {
	// The old profile loses YouTube temporarily during the late confirmation.
	// An unrelated recovery on Discord must not authorize losing YouTube.
	for _, dns := range []bool{false, true} {
		req := networkRequest("browser", "video", "chat")
		if !dns {
			req.Scope = ""
			req.DNS = nil
		}
		var e *engine
		var saves int
		original := profiles.Selection{Profile: "secure", Services: req.Services}
		c, engine := setup(t, System{OptimizeDNS: networkPlan,
			EnableDNS: func(catalog.Plan, string) (func() error, error) { return func() error { return nil }, nil },
			Remember:  func(profiles.Selection) error { saves++; return nil },
			Probe: func(_ context.Context, _ []string, n int) probe.Report {
				switch current(e) {
				case "secure":
					if n == 3 {
						return paired(n, 110, 0)
					}
				case "local", profiles.SmartBrowser:
					return paired(n, 0, 110)
				}
				return paired(n, 0, 0)
			}})
		e = engine
		begin(t, c, Request{Action: "start", Selection: original})
		finish(t, c)
		begin(t, c, req)
		s := finish(t, c)
		if s.Error != "" || s.Best != "" || s.Plan != nil || saves != 1 || current(e) != "secure" ||
			s.Measurements[len(s.Measurements)-1].Profile != profiles.SmartBrowser {
			t.Fatalf("dns=%v: dropped an originally accessible service: %+v", dns, s)
		}
	}
}

func TestTuneAlreadyRunningWinner(t *testing.T) {
	req := Request{Action: "tune", Network: new(int), Selection: profiles.Selection{Profile: "local", Services: []string{"youtube", "discord"}}}
	var e *engine
	var checks []string
	c, engine := setup(t, System{Probe: func(_ context.Context, _ []string, n int) probe.Report {
		id := current(e)
		checks = append(checks, id)
		if id == "local" {
			return paired(n, 90, 90)
		}
		return paired(n, 0, 0)
	}})
	e = engine
	start := Request{Action: "start", Selection: req.Selection}
	begin(t, c, start)
	finish(t, c)
	begin(t, c, req)
	s := finish(t, c)
	if s.Error != "" || current(e) != "local" || c.recent == nil || slices.Contains(checks, profiles.SmartBrowser) ||
		s.Measurements[len(s.Measurements)-1].Profile != "verify-previous" {
		t.Fatalf("unnecessary joint restart: %v, %+v", checks, s)
	}
	process := e.last
	begin(t, c, start)
	finish(t, c)
	begin(t, c, req)
	if s = finish(t, c); !s.QuickCheck || e.last != process {
		t.Fatalf("repeat selection lost verification: %+v", s)
	}
}
