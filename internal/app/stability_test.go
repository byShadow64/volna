package app

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestTuneRejectsMisleadingRecovery(t *testing.T) {
	for _, mode := range []string{"direct service recovered", "lost early access", "partial final pass", "previous profile overlaps"} {
		t.Run(mode, func(t *testing.T) {
			var c *Controller
			var e *engine
			var saved []profiles.Selection
			var previous bool
			c, e = setup(t, System{
				Proxy:    true, // one local browser candidate, no secure profile
				Remember: func(s profiles.Selection) error { saved = append(saved, s); return nil },
				Probe: func(_ context.Context, _ []string, n int) probe.Report {
					switch current(e) {
					case Direct:
						if mode == "direct service recovered" && n == 5 {
							return paired(n, 100, 0)
						}
						if mode == "lost early access" && n == 3 {
							return paired(n, 0, 100)
						}
						return paired(n, 0, 0)
					case "local":
						if n == 5 {
							previous = true
							return paired(n, 40, 0)
						}
						if mode == "previous profile overlaps" || mode == "lost early access" {
							return paired(n, 100, 100)
						}
						return paired(n, 100, 0)
					case profiles.SmartBrowser:
						switch mode {
						case "partial final pass":
							return paired(3, 100, 0)
						case "lost early access":
							return paired(n, 100, 0)
						}
						return paired(n, 100, 100)
					default:
						t.Errorf("unexpected profile %q", current(e))
						return probe.Report{}
					}
				},
			})
			var original *profiles.Selection
			if mode == "previous profile overlaps" {
				original = &profiles.Selection{Profile: "local", Services: []string{"youtube"}}
				begin(t, c, Request{Action: "start", Selection: *original})
				finish(t, c)
			}
			begin(t, c, Request{Action: "tune", Selection: profiles.Selection{
				Profile: "local", Services: []string{"youtube", "discord"},
			}})
			s := finish(t, c)
			if (s.Error != "") != (mode == "partial final pass") || s.Plan != nil || s.Best != "" ||
				!reflect.DeepEqual(s.Active, original) || previous != (original != nil) {
				t.Fatalf("misleading verification changed the active profile: %+v", s)
			}
			if original == nil && len(saved) != 0 || original != nil && !reflect.DeepEqual(saved, []profiles.Selection{*original}) {
				t.Fatalf("saved trial: %+v", saved)
			}
			if mode != "partial final pass" && s.Measurements[len(s.Measurements)-1].Profile != profiles.SmartBrowser {
				t.Fatal("test did not reach the joint verification")
			}
		})
	}
}

func TestComparisonPublishesOnlyAfterRestore(t *testing.T) {
	for _, mode := range []string{"late cancellation", "restore error"} {
		t.Run(mode, func(t *testing.T) {
			c, e := setup(t, System{Supported: true, Probe: func(context.Context, []string, int) probe.Report {
				return sample(115, 150)
			}})
			startOriginal(t, c)
			restoring, proceed := make(chan struct{}), make(chan struct{})
			e.onLaunch = func(_ context.Context, s profiles.Selection) error {
				if slices.Contains(s.Services, "discord") {
					close(restoring)
					<-proceed
					if mode == "restore error" {
						return errors.New("restore error")
					}
				}
				return nil
			}
			begin(t, c, request("compare"))
			wait(t, restoring)
			during := c.Snapshot()
			if mode == "late cancellation" {
				begin(t, c, request("cancel"))
			}
			close(proceed)
			after := finish(t, c)
			if during.Best != "" || after.Best != "" || len(after.Measurements) != 4 ||
				(after.Error != "") != (mode == "restore error") {
				t.Fatalf("stale comparison: during %q, after %+v", during.Best, after)
			}
		})
	}
}

func TestResultsFollowConnection(t *testing.T) {
	c, _ := setup(t, System{
		Supported: true, SelectDNS: dnsPlan,
		EnableDNS: func(catalog.Plan, string) (func() error, error) { return func() error { return nil }, nil },
		Probe:     func(context.Context, []string, int) probe.Report { return sample(120, 110) },
	})
	run := func(r Request) State {
		t.Helper()
		begin(t, c, r)
		s := finish(t, c)
		if s.Error != "" {
			t.Fatalf("%s: %v", r.Action, s.Error)
		}
		return s
	}
	empty := func(s State) {
		t.Helper()
		if s.Plan != nil || s.Best != "" || len(s.Measurements)+len(s.Tested) != 0 || s.Reference == nil {
			t.Fatalf("wrong results after changing the connection: %+v", s)
		}
	}
	run(request("reference"))
	run(request("check"))
	empty(run(request("start")))
	run(request("check"))
	empty(run(request("stop")))
	run(request("compare"))
	if s := run(request("start")); len(s.Measurements) != 4 || s.Best != Direct {
		t.Fatalf("historical comparison lost on start: %+v", s)
	}
	empty(run(dnsRequest("browser", "google")))
	if c.Start(request("reference")) == nil {
		t.Fatal("external baseline accepted with active DNS")
	}
	run(request("check"))
	empty(run(request("dns-off")))
}

func TestLateStopDoesNotRestartProfile(t *testing.T) {
	c, e := setup(t, System{Supported: true, Recover: true})
	startOriginal(t, c)
	e.last.stopErr = errors.New("stop timed out")
	begin(t, c, request("stop"))
	if s := finish(t, c); s.Error == "" {
		t.Fatal("expected a stop failure")
	}
	e.last.stopErr = nil
	close(e.last.done)
	if s := c.Snapshot(); s.Busy != "" || s.Active != nil {
		t.Fatalf("automatic restart after user-requested stop: %+v", s)
	}
}

func TestStopDuringRecovery(t *testing.T) {
	for _, action := range []string{"stop", "cancel"} {
		t.Run(action, func(t *testing.T) {
			disables := 0
			sys := dnsSystem(func() error { disables++; return nil })
			sys.Recover = true
			c, e := setup(t, sys)
			startOriginal(t, c)
			begin(t, c, dnsRequest("browser", "google"))
			finish(t, c)
			close(e.last.done)
			if s := c.Snapshot(); s.Busy != "recover" {
				t.Fatalf("recovery not scheduled: %+v", s)
			}
			begin(t, c, request(action))
			s := finish(t, c)
			stopped := action == "stop"
			if s.Active != nil || s.Error != "" || len(e.launches) != 1 || (s.DNS == nil) != stopped ||
				(disables == 1) != stopped || (s.Message == stoppedMessage) != stopped {
				t.Fatalf("after %s: %+v, disables=%d", action, s, disables)
			}
		})
	}
}
