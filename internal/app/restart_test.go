package app

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestRepeatStartKeepsSession(t *testing.T) {
	for _, profile := range []string{"local", "split", profiles.SmartBrowser, profiles.SmartSystem} {
		t.Run(profile, func(t *testing.T) {
			selection := profiles.Selection{Profile: profile, Services: []string{"youtube", "discord"}}
			scope := "windows"
			if profiles.Native(profile) {
				scope = "browser"
			}
			if selection.Generated() {
				selection.Routes = map[string]string{"youtube": profiles.For(profile)[0].ID, "discord": Direct}
			}
			var saves, releases int
			sys := dnsSystem(func() error { releases++; return nil })
			sys.Remember = func(profiles.Selection) error { saves++; return nil }
			sys.Probe = func(context.Context, []string, int) probe.Report { return paired(1, 150, 100) }
			c, e := setup(t, sys)
			begin(t, c, Request{Action: "start", Selection: selection})
			active := finish(t, c).Active
			process := e.last
			begin(t, c, dnsRequest(scope, "google"))
			finish(t, c)
			begin(t, c, Request{Action: "check", Selection: selection})
			before := finish(t, c)
			if len(before.Measurements) != 1 || before.Scope != scope {
				t.Fatal(before)
			}

			selection.Services = []string{"discord", "youtube"}
			selection.Routes = maps.Clone(selection.Routes)
			recent := &recentTune{}
			c.recent = recent
			begin(t, c, Request{Action: "start", Selection: selection})
			s := finish(t, c)
			if s.Error != "" || s.Active != active || e.last != process || !process.running() ||
				len(e.launches) != 1 || saves != 1 || releases != 0 || !maps.Equal(s.DNS, before.DNS) ||
				c.recent != recent || !reflect.DeepEqual(s.Measurements, before.Measurements) {
				t.Fatalf("restarted or lost state: %+v, launches=%v saves=%d DNS releases=%d", s, e.launches, saves, releases)
			}
		})
	}
}

func TestManualStartReplacesDifferentSelection(t *testing.T) {
	c, e := setup(t, System{})
	for i, sel := range []profiles.Selection{
		{Profile: "local", Services: []string{"youtube"}},
		{Profile: "local", Services: []string{"discord"}},
		{Profile: "local", Services: []string{"discord", "youtube"}},
		{Profile: "secure", Services: []string{"discord", "youtube"}},
		{Profile: profiles.SmartBrowser, Services: []string{"discord", "youtube"}, Routes: map[string]string{"discord": "secure", "youtube": "secure"}},
		{Profile: profiles.SmartBrowser, Services: []string{"discord", "youtube"}, Routes: map[string]string{"discord": Direct, "youtube": "secure"}},
	} {
		old := e.last
		begin(t, c, Request{Action: "start", Selection: sel})
		s := finish(t, c)
		if s.Error != "" || !reflect.DeepEqual(s.Active, &sel) || len(e.launches) != i+1 || old.running() || !e.last.running() {
			t.Fatalf("wrong switch at %d: %+v, launches=%v", i, s, e.launches)
		}
	}
}

func TestRepeatStartRetriesFailedSave(t *testing.T) {
	for _, action := range []string{"start", "tune"} {
		t.Run(action, func(t *testing.T) {
			var saved []profiles.Selection
			var e *engine
			c, e := setup(t, System{
				Proxy: true,
				Remember: func(sel profiles.Selection) error {
					saved = append(saved, sel)
					if len(saved) < 3 {
						return errors.New("disk full")
					}
					return nil
				},
				Probe: func(_ context.Context, _ []string, rounds int) probe.Report {
					if current(e) == Direct {
						return paired(rounds, 0, 0)
					}
					return paired(rounds, 110, 150)
				},
			})
			begin(t, c, Request{Action: action, Selection: profiles.Selection{Profile: "local", Services: []string{"youtube", "discord"}}})
			s := finish(t, c)
			if s.Active == nil || len(saved) != 1 || !strings.Contains(s.Message, "не удалось") {
				t.Fatal(s, saved)
			}
			process := e.last
			reordered := *s.Active
			reordered.Services = []string{"discord", "youtube"}
			// A check replaces the notice, but must not lose the retry.
			begin(t, c, Request{Action: "check", Selection: reordered})
			finish(t, c)
			for i, count := range []int{2, 3, 3} {
				begin(t, c, Request{Action: "start", Selection: reordered})
				got := finish(t, c)
				if got.Error != "" || got.Active != s.Active || e.last != process || len(saved) != count ||
					!reflect.DeepEqual(saved[count-1], *s.Active) || strings.Contains(got.Message, "не удалось") != (i == 0) {
					t.Fatalf("attempt %d: %+v, saved=%v", i, got, saved)
				}
			}
		})
	}
}

func TestRepeatStartRetriesFailedStop(t *testing.T) {
	for _, action := range []string{"stop", "start"} {
		t.Run(action, func(t *testing.T) {
			c, e := setup(t, System{Supported: true})
			startOriginal(t, c)
			old := e.last
			old.stopErr = errors.New("stop timeout")
			defer func() { old.stopErr = nil }()
			same := Request{Action: "start", Selection: *c.Snapshot().Active}
			for _, req := range []Request{request(action), same} {
				begin(t, c, req)
				if s := finish(t, c); s.Error != "stop timeout" || e.last != old || !old.running() {
					t.Fatal(s)
				}
			}
			old.stopErr = nil
			for range 2 {
				begin(t, c, same)
				requireOriginal(t, finish(t, c))
			}
			if old.running() || len(e.launches) != 2 || !e.last.running() {
				t.Fatal(e.launches)
			}
		})
	}
}

func TestManualStartAfterExit(t *testing.T) {
	c, e := setup(t, System{Supported: true})
	startOriginal(t, c)
	active := c.Snapshot().Active
	old := e.last
	c.recent = &recentTune{}
	close(old.done) // Simulate exit between Start's reapLocked and the worker.
	if _, err := c.manualStart(t.Context(), *active, active); err != nil || e.last == old || !e.last.running() || c.recent != nil {
		t.Fatal(err, e.launches)
	}
}

func TestRepeatStartPreservesRecoveryLimit(t *testing.T) {
	c, e := setup(t, System{Supported: true, Recover: true})
	startOriginal(t, c)
	close(e.last.done)
	c.Snapshot() // Schedule the one automatic recovery before waiting.
	s := finish(t, c)
	requireOriginal(t, s)
	recovered := e.last
	begin(t, c, Request{Action: "start", Selection: *s.Active})
	requireOriginal(t, finish(t, c))
	if e.last != recovered || len(e.launches) != 2 {
		t.Fatal("duplicate start replaced a healthy recovered process")
	}
	close(recovered.done)
	if s = c.Snapshot(); s.Busy != "" || s.Active != nil || s.Error == "" {
		t.Fatalf("duplicate start rearmed automatic recovery: %+v", s)
	}
}

func TestManualStartRejectsExitedReplacement(t *testing.T) {
	var saved []string
	c, e := setup(t, System{Supported: true, Remember: func(sel profiles.Selection) error {
		saved = append(saved, sel.Profile)
		return nil
	}})
	startOriginal(t, c)
	launch := c.sys.Launch
	c.sys.Launch = func(ctx context.Context, sel profiles.Selection) (Process, error) {
		p, err := launch(ctx, sel)
		if sel.Profile == "split" {
			e.last.exitErr = errors.New("early exit")
			close(e.last.done)
		}
		return p, err
	}
	begin(t, c, request("start"))
	s := finish(t, c)
	requireOriginal(t, s)
	if s.Error != "early exit" || !e.last.running() || !slices.Equal(saved, []string{"reverse"}) {
		t.Fatal(s, saved)
	}
}

// An interrupted comparison can leave the trial engine waiting for Windows
// to confirm shutdown. The trial must never become the user's fallback.
func TestPendingTrialCannotBeRestored(t *testing.T) {
	for _, action := range []string{"start", "compare", "tune"} {
		t.Run(action, func(t *testing.T) {
			var e *engine
			pending := errors.New("stop timeout")
			c, e := setup(t, System{Supported: true, Probe: func(context.Context, []string, int) probe.Report {
				if e.last.running() {
					e.last.stopErr = pending
				}
				return sample(150, 150)
			}})
			begin(t, c, request("compare"))
			s := finish(t, c)
			if s.Active == nil || !e.last.running() || !strings.Contains(s.Error, pending.Error()) {
				t.Fatal(s)
			}
			e.last.stopErr = nil // Windows now confirms termination on retry.
			problem := errors.New("operation failed")
			c.sys.Preflight = func() error { return problem }
			e.onLaunch = func(_ context.Context, sel profiles.Selection) error {
				if sel.Profile == "reverse" {
					return problem
				}
				return nil
			}
			req := request(action)
			req.Profile = "reverse"
			begin(t, c, req)
			s = finish(t, c)
			if s.Error != problem.Error() || s.Active != nil || e.last.running() || c.stopPending {
				t.Fatalf("unexpected rollback: %+v, launches=%v", s, e.launches)
			}
		})
	}
}

func TestCloseDuringLaunchNeverSavesSelection(t *testing.T) {
	saves := 0
	c, e := setup(t, System{Supported: true, Remember: func(profiles.Selection) error { saves++; return nil }})
	launch := c.sys.Launch
	entered := make(chan struct{})
	c.sys.Launch = func(ctx context.Context, s profiles.Selection) (Process, error) {
		p, err := launch(ctx, s)
		close(entered)
		<-ctx.Done()
		// Native startup may have succeeded before noticing cancellation.
		return p, err
	}
	begin(t, c, request("start"))
	wait(t, entered)
	if err := c.Close(); err != nil || saves != 0 || e.last.running() {
		t.Fatalf("close during launch: err=%v saves=%d running=%v", err, saves, e.last.running())
	}
}
