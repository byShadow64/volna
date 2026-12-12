package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

type fakeProcess struct {
	done             chan struct{}
	exitErr, stopErr error
}

func (p *fakeProcess) Done() <-chan struct{} { return p.done }
func (p *fakeProcess) Err() error            { return p.exitErr }
func (p *fakeProcess) Stop() error {
	if p.stopErr != nil {
		return p.stopErr
	}
	if p.running() {
		close(p.done)
	}
	return nil
}

func (p *fakeProcess) running() bool {
	if p == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

type engine struct {
	last     *fakeProcess
	launches []string
	onLaunch func(context.Context, profiles.Selection) error
}

func setup(t *testing.T, sys System) (*Controller, *engine) {
	t.Helper()
	e := &engine{}
	sys.Launch = func(ctx context.Context, sel profiles.Selection) (Process, error) {
		if e.last.running() {
			t.Error("overlapping engines")
		}
		e.launches = append(e.launches, sel.Profile)
		if e.onLaunch != nil {
			if err := e.onLaunch(ctx, sel); err != nil {
				return nil, err
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e.last = &fakeProcess{done: make(chan struct{})}
		return e.last, nil
	}
	if sys.Ready == nil {
		sys.Ready = func() bool { return sys.Supported }
	}
	c := New(sys)
	t.Cleanup(func() {
		if err := c.Close(); err != nil || e.last.running() {
			t.Errorf("cleanup failed: %v, running: %v", err, e.last.running())
		}
	})
	return c, e
}

func request(action string) Request {
	return Request{Action: action, Selection: profiles.Selection{Profile: "split", Services: []string{"youtube"}}}
}

func begin(t *testing.T, c *Controller, req Request) {
	t.Helper()
	if err := c.Start(req); err != nil {
		t.Fatalf("%s: %v", req.Action, err)
	}
}

func wait(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatal("operation stalled")
	}
}

func finish(t *testing.T, c *Controller) State {
	t.Helper()
	wait(t, c.done)
	s := c.Snapshot()
	if s.Busy != "" || s.Progress != "" {
		t.Fatalf("operation still active: %+v", s)
	}
	return s
}

func requireOriginal(t *testing.T, s State) {
	t.Helper()
	if s.Active == nil || s.Active.Profile != "reverse" || !slices.Equal(s.Active.Services, []string{"discord"}) {
		t.Fatalf("original profile and services not restored: %+v", s)
	}
}

func startOriginal(t *testing.T, c *Controller) {
	t.Helper()
	begin(t, c, Request{Action: "start", Selection: profiles.Selection{Profile: "reverse", Services: []string{"discord"}}})
	requireOriginal(t, finish(t, c))
}

func sample(first, second int) probe.Report {
	r := probe.Report{Total: 2, MedianMs: first, Results: []probe.Result{
		{Service: "youtube", Host: "www.youtube.com", OK: first > 0, Ms: first},
		{Service: "youtube", Host: "i.ytimg.com", OK: second > 0, Ms: second},
	}}
	if first > 0 {
		r.Passed++
	}
	if second > 0 {
		r.Passed++
		r.MedianMs = (first + second) / 2
	}
	return r
}

func TestComparison(t *testing.T) {
	for _, tc := range []struct {
		name, best string
		reports    map[string]probe.Report
	}{
		// Reverse improves on split but loses too much time on the first
		// endpoint compared with direct access. Check both baselines.
		{"coverage", "split", map[string]probe.Report{
			Direct: sample(300, 0), "split": sample(380, 700),
			"reverse": sample(460, 100), "combined": sample(390, 900),
		}},
		{"no gain", Direct, map[string]probe.Report{Direct: sample(300, 300), "split": sample(300, 300)}},
		{"nothing worked", "none", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var e *engine
			var c *Controller
			c, e = setup(t, System{Supported: true, Probe: func(_ context.Context, services []string, rounds int) probe.Report {
				if rounds != 3 || !slices.Equal(services, []string{"youtube"}) {
					t.Errorf("unexpected probe %v x%d", services, rounds)
				}
				id := Direct
				if e.last.running() {
					id = e.launches[len(e.launches)-1]
				}
				if report, ok := tc.reports[id]; ok {
					return report
				}
				return sample(0, 0)
			}})
			startOriginal(t, c)
			begin(t, c, request("compare"))
			s := finish(t, c)
			requireOriginal(t, s)
			if s.Error != "" || s.Best != tc.best || len(s.Measurements) != len(profiles.Options)+1 ||
				!slices.Equal(s.Tested, []string{"youtube"}) || !e.last.running() {
				t.Fatalf("comparison: %+v", s)
			}
			for i, m := range s.Measurements {
				want := Direct
				if i > 0 {
					want = profiles.Options[i-1].ID
				}
				if m.Profile != want {
					t.Fatalf("measurement %d: got %q, want %q", i, m.Profile, want)
				}
			}
		})
	}
}

func TestFailedSwitchRollback(t *testing.T) {
	for _, restoreFails := range []bool{false, true} {
		c, e := setup(t, System{Supported: true})
		startOriginal(t, c)
		e.onLaunch = func(_ context.Context, sel profiles.Selection) error {
			if sel.Profile == "split" {
				return errors.New("launch failed")
			}
			if restoreFails {
				return errors.New("restore failed")
			}
			return nil
		}
		begin(t, c, request("start"))
		s := finish(t, c)
		if !strings.Contains(s.Error, "launch failed") || strings.Contains(s.Error, "restore failed") != restoreFails {
			t.Fatalf("incorrect error: %+v", s)
		}
		if !restoreFails {
			requireOriginal(t, s)
		} else if s.Active != nil || e.last.running() {
			t.Fatalf("phantom process: %+v", s)
		}
	}
}

func TestStopFailurePreventsReplacement(t *testing.T) {
	c, e := setup(t, System{Supported: true})
	startOriginal(t, c)
	e.last.stopErr = errors.New("stop failure")
	defer func() { e.last.stopErr = nil }()
	begin(t, c, request("start"))
	s := finish(t, c)
	requireOriginal(t, s)
	if s.Error != "stop failure" || len(e.launches) != 1 {
		t.Fatalf("unsafe replacement: %+v", s)
	}
	e.last.stopErr = nil
	begin(t, c, request("stop"))
	if s = finish(t, c); s.Active != nil || s.Error != "" || e.last.running() {
		t.Fatalf("stop: %+v", s)
	}
}

func TestCancelOrCloseDuringComparison(t *testing.T) {
	for _, action := range []string{"cancel", "close"} {
		t.Run(action, func(t *testing.T) {
			entered := make(chan struct{})
			var c *Controller
			var e *engine
			c, e = setup(t, System{Supported: true, Probe: func(ctx context.Context, _ []string, _ int) probe.Report {
				if e.last.running() {
					close(entered)
					<-ctx.Done()
				}
				return sample(300, 0)
			}})
			startOriginal(t, c)
			begin(t, c, request("compare"))
			wait(t, entered)
			for _, other := range []string{"compare", "check", "start", "stop", "install"} {
				if c.Start(request(other)) == nil {
					t.Fatalf("accepted concurrent %s", other)
				}
			}
			if action == "cancel" {
				begin(t, c, request("cancel"))
			} else if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			s := finish(t, c)
			if s.Error != "" || len(s.Measurements) != 1 || s.Measurements[0].Profile != Direct || s.Best != "" {
				t.Fatalf("cancelled result: %+v", s)
			}
			if action == "cancel" {
				requireOriginal(t, s)
				if !e.last.running() || len(e.launches) != 3 {
					t.Fatalf("rollback: %v", e.launches)
				}
			} else if s.Active != nil || e.last.running() || len(e.launches) != 2 || c.Start(request("start")) == nil {
				t.Fatalf("unexpected restart during close: %+v, %v", s, e.launches)
			}
		})
	}
}

func TestCancelDuringLaunch(t *testing.T) {
	for _, tc := range []struct {
		name             string
		cleanup, restore error
	}{
		{"normal", nil, nil},
		{"cleanup", errors.New("cleanup failed"), nil},
		{"restore", nil, errors.New("restore failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, e := setup(t, System{Supported: true, Probe: func(context.Context, []string, int) probe.Report { return sample(0, 0) }})
			startOriginal(t, c)
			entered := make(chan struct{})
			e.onLaunch = func(ctx context.Context, sel profiles.Selection) error {
				if sel.Profile == "split" {
					close(entered)
					<-ctx.Done()
					return errors.Join(ctx.Err(), tc.cleanup) // Same wrapping as runner's startup cancellation.
				}
				return tc.restore
			}
			begin(t, c, request("compare"))
			wait(t, entered)
			begin(t, c, request("cancel"))
			s := finish(t, c)
			if tc.restore == nil {
				requireOriginal(t, s)
			} else if s.Active != nil {
				t.Fatalf("phantom process: %+v", s)
			}
			if want := errors.Join(tc.cleanup, tc.restore); want != nil {
				if !strings.Contains(s.Error, want.Error()) {
					t.Fatalf("lost failure on cancellation: %+v", s)
				}
			} else if s.Error != "" || s.Message == "" {
				t.Fatalf("ordinary cancellation shown as failure: %+v", s)
			}
		})
	}
}

func TestCancelInstall(t *testing.T) {
	entered := make(chan struct{})
	c, _ := setup(t, System{Supported: true, Ready: func() bool { return false },
		Install: func(ctx context.Context, _ func(string)) error {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	begin(t, c, request("install"))
	wait(t, entered)
	begin(t, c, request("cancel"))
	if s := finish(t, c); s.Ready || s.Message == "" || s.Error != "" {
		t.Fatalf("cancelled installation: %+v", s)
	}
}

func TestInstallAndDiagnostics(t *testing.T) {
	ready := false
	entered, release := make(chan struct{}), make(chan struct{})
	c, e := setup(t, System{
		Supported: true, Ready: func() bool { return ready },
		Install: func(ctx context.Context, progress func(string)) error {
			progress("installing")
			close(entered)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				ready = true
				return nil
			}
		},
		Probe: func(_ context.Context, services []string, rounds int) probe.Report {
			if rounds != 1 {
				t.Errorf("diagnostic rounds %d", rounds)
			}
			r := sample(200, 100)
			if slices.Equal(services, []string{"discord"}) {
				r.Results[0].Service, r.Results[0].Host = "discord", "discord.com"
				r.Results[1].Service, r.Results[1].Host = "discord", "cdn.discordapp.com"
			}
			return r
		},
	})
	for _, req := range []Request{request("start"), request("compare"), request("bogus"), {Action: "check"}} {
		if c.Start(req) == nil {
			t.Fatalf("accepted invalid request %+v", req)
		}
	}
	begin(t, c, request("check"))
	if s := finish(t, c); s.Ready || s.Error != "" || len(s.Measurements) != 1 || s.Measurements[0].Profile != Direct {
		t.Fatalf("direct diagnostics: %+v", s)
	}
	begin(t, c, request("install"))
	wait(t, entered)
	if s := c.Snapshot(); s.Progress != "installing" || s.Busy != "install" || s.Ready {
		t.Fatalf("install progress: %+v", s)
	}
	close(release)
	if s := finish(t, c); !s.Ready || s.Error != "" {
		t.Fatalf("install: %+v", s)
	}
	startOriginal(t, c)
	if c.Start(request("install")) == nil {
		t.Fatal("install accepted with live engine")
	}
	begin(t, c, request("check"))
	s := finish(t, c)
	requireOriginal(t, s)
	if s.Error != "" || len(s.Measurements) != 1 || s.Measurements[0].Profile != "reverse" ||
		!slices.Equal(s.Tested, s.Active.Services) || len(e.launches) != 1 {
		t.Fatalf("active diagnostics: %+v", s)
	}
}

func TestUnexpectedExit(t *testing.T) {
	for _, duringCheck := range []bool{false, true} {
		var e *engine
		var c *Controller
		c, e = setup(t, System{Supported: true, Probe: func(context.Context, []string, int) probe.Report {
			close(e.last.done)
			return sample(200, 100)
		}})
		startOriginal(t, c)
		e.last.exitErr = errors.New("engine exited")
		if duringCheck {
			begin(t, c, request("check"))
			finish(t, c)
		} else {
			close(e.last.done)
		}
		if s := c.Snapshot(); s.Active != nil || s.Error != "engine exited" || s.Message != "" || len(s.Measurements) != 0 {
			t.Fatalf("stale result after exit: %+v", s)
		}
	}
}

func TestBrowserProfilesNeedNoEngineInstall(t *testing.T) {
	c, e := setup(t, System{Probe: func(context.Context, []string, int) probe.Report { return sample(200, 100) }})
	for _, action := range []string{"start", "compare", "install"} {
		if c.Start(request(action)) == nil {
			t.Fatalf("Windows operation accepted while unsupported: %s", action)
		}
	}
	req := request("compare")
	req.Profile = "secure"
	begin(t, c, req)
	s := finish(t, c)
	if s.Error != "" || s.Best != Direct || s.Active != nil || e.last.running() || !slices.Equal(e.launches, []string{"local", "secure"}) {
		t.Fatalf("browser comparison: %+v, launches: %v", s, e.launches)
	}
	req.Action = "start"
	begin(t, c, req)
	s = finish(t, c)
	if s.Error != "" || s.Active == nil || s.Active.Profile != "secure" || !e.last.running() {
		t.Fatalf("browser startup: %+v", s)
	}
}

func TestComparisonExitRestoresOriginal(t *testing.T) {
	var c *Controller
	var e *engine
	c, e = setup(t, System{Supported: true, Probe: func(context.Context, []string, int) probe.Report {
		if e.last.running() {
			e.last.exitErr = errors.New("candidate exited")
			close(e.last.done)
		}
		return sample(200, 100)
	}})
	startOriginal(t, c)
	begin(t, c, request("compare"))
	s := finish(t, c)
	requireOriginal(t, s)
	if s.Error == "" || s.Best != "" || len(s.Measurements) != 1 || !e.last.running() {
		t.Fatalf("failed candidate: %+v", s)
	}
}
