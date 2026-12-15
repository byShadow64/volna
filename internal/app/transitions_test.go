package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestUnavailableActionsDoNotStartWorker(t *testing.T) {
	c, _ := setup(t, System{Supported: true})
	for _, r := range []Request{
		{Action: "dns-port"}, {Action: "dns-ping"}, {Action: "install"}, {Action: "reference"},
		networkRequest("windows", "missing"), networkRequest("windows", "chat"),
	} {
		if err := c.Start(r); err == nil || c.Snapshot().Busy != "" {
			t.Fatalf("unavailable action was accepted: %+v", r)
		}
	}
}

func TestDuplicateAIReferenceRejected(t *testing.T) {
	report := threeServices(3, 50, 50, 50)
	report.Results[len(report.Results)-1].Host = "chatgpt.com"
	if completeAI(report) {
		t.Fatal("duplicate site completed the indivisible AI sample")
	}
}

func TestCancelledCheckDropsStaleCounters(t *testing.T) {
	entered := make(chan struct{})
	c, _ := setup(t, System{Probe: func(ctx context.Context, _ []string, _ int) probe.Report {
		close(entered)
		<-ctx.Done()
		return sample(50, 50)
	}})
	begin(t, c, request("check"))
	wait(t, entered)
	begin(t, c, Request{Action: "cancel"})
	if s := finish(t, c); s.Error != "" || s.Tested != nil || c.lastCheck || s.Measurements != nil || !strings.Contains(s.Message, "отменена") {
		t.Fatalf("stale measurements: %+v", s)
	}
}

func TestExpiredTuneCannotInstallOrApply(t *testing.T) {
	c, e := setup(t, System{Install: func(context.Context, func(string)) error { t.Error("installed on timeout"); return nil }})
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	c.done, c.cancel, c.state.Busy = make(chan struct{}), cancel, "tune"
	c.run(ctx, request("tune"), nil)
	if s := finish(t, c); !strings.Contains(s.Error, "три минуты") || s.Message != "" || s.AutoManaged || s.Active != nil {
		t.Fatalf("timeout: %+v", s)
	}
	r := rememberedRequest()
	if _, err := c.runTune(ctx, r, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if _, err := c.manualStart(ctx, r.Selection, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err := c.start(ctx, r.Selection); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if _, err := c.probe(ctx, r.Services, 3); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if len(e.launches) != 0 {
		t.Fatalf("launched after deadline: %v", e.launches)
	}
}

func TestCancelledAfterEnginePreparation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	installed := false
	c, e := setup(t, System{Supported: true, Ready: func() bool { return installed }, Install: func(context.Context, func(string)) error { installed = true; cancel(); return nil }})
	if _, err := c.runTune(ctx, request("tune"), nil); !errors.Is(err, context.Canceled) || !installed || len(e.launches) != 0 {
		t.Fatalf("continued after cancellation: %v", err)
	}
}

func TestProcessExitAndDiagnosticReportSameFailureOnce(t *testing.T) {
	var e *engine
	fault := errors.New("engine failed")
	c, e := setup(t, System{Supported: true, CheckDNSPort: func() (string, error) {
		e.last.exitErr = fault
		close(e.last.done)
		return "", fault
	}})
	startOriginal(t, c)
	begin(t, c, Request{Action: "dns-port"})
	if s := finish(t, c); s.Active != nil || s.Error != fault.Error() {
		t.Fatalf("lost or duplicated failure: %+v", s)
	}
}

func TestCancelledOrCrashedPlanCannotBecomeReference(t *testing.T) {
	for _, stage := range []string{"cancelled", "crashed"} {
		t.Run(stage, func(t *testing.T) {
			c, e := setup(t, System{})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			plan := profiles.Selection{Profile: profiles.SmartBrowser, Services: []string{"youtube", "discord"}, Routes: map[string]string{"youtube": "local", "discord": Direct}}
			if err := c.start(ctx, plan); err != nil {
				t.Fatal(err)
			}
			if stage == "cancelled" {
				cancel()
			} else {
				close(e.last.done)
			}
			joint := paired(5, 100, 100)
			trial := new(tuneTrial)
			if _, err := c.commitPlan(ctx, plan, joint, trial, true); err == nil {
				t.Fatal("committed obsolete plan")
			}
			if _, err := c.keepConnection(ctx, nil, plan.Profile, joint, true); err == nil {
				t.Fatal("kept obsolete plan")
			}
			if _, _, err := c.screen(ctx, plan.Services, c.candidates(plan.Profile), &tuneTrial{direct: &joint}, nil); err == nil {
				t.Fatal("continued screening")
			}
			if s := c.Snapshot(); s.Plan != nil || s.QuickCheck || s.MemoryHit || trial.proven != nil || len(e.launches) != 1 {
				t.Fatalf("obsolete result: %+v", s)
			}
		})
	}
}

func TestDNSCleanupErrorPreservesCause(t *testing.T) {
	cause := errors.New("DNS listener still required")
	if !errors.Is(errors.Join(errors.New("activation failed"), &DNSCleanupError{Err: cause}), cause) {
		t.Fatal("lost cleanup cause")
	}
}

func TestCleanupFailureDisablesCrashRecovery(t *testing.T) {
	c, e := setup(t, System{Supported: true, Recover: true})
	startOriginal(t, c)
	e.last.stopErr = errors.New("job cleanup failed")
	e.last.exitErr = errors.Join(errors.New("unexpected exit"), e.last.stopErr)
	close(e.last.done)
	if s := c.Snapshot(); s.Busy != "" || s.Active != nil || !strings.Contains(s.Error, "job cleanup failed") {
		t.Fatalf("restart despite failed cleanup: %+v", s)
	}
}

func TestBusyEnginePreventsNewExperiment(t *testing.T) {
	for _, action := range []string{"compare", "tune"} {
		t.Run(action, func(t *testing.T) {
			c, e := setup(t, System{Supported: true, Probe: func(context.Context, []string, int) probe.Report { return sample(80, 90) }})
			startOriginal(t, c)
			e.last.stopErr = errors.New("cannot stop")
			begin(t, c, request(action))
			s := finish(t, c)
			e.last.stopErr = nil
			requireOriginal(t, s)
			if s.Error != "cannot stop" || len(e.launches) != 1 || !e.last.running() {
				t.Fatalf("disturbed running engine: %+v", s)
			}
		})
	}
}

func TestVerificationFailureRestoresPriorProfile(t *testing.T) {
	for _, stage := range []string{"initial", "direct", "start previous", "previous", "stop previous", "restore failed"} {
		t.Run(stage, func(t *testing.T) {
			r := rememberedRequest()
			var e *engine
			verifying := false
			c, e := setup(t, System{Probe: func(_ context.Context, _ []string, n int) probe.Report {
				id := current(e)
				if id == "secure" && len(e.launches) == 1 && stage == "initial" {
					return probe.Report{}
				}
				if n == 5 && id == Direct {
					verifying = true
					if stage == "direct" || stage == "restore failed" {
						return probe.Report{}
					}
				}
				if n == 5 && id == "secure" {
					if stage == "previous" {
						return probe.Report{}
					}
					if stage == "stop previous" {
						e.last.stopErr = errors.New("stop failed")
					}
				}
				if id == "local" {
					return paired(n, 100, 100)
				}
				return paired(n, 500, 500)
			}})
			e.onLaunch = func(_ context.Context, s profiles.Selection) error {
				if s.Profile == "secure" && verifying && (stage == "start previous" || stage == "restore failed") {
					verifying = false
					return errors.New("profile unavailable")
				}
				return nil
			}
			begin(t, c, Request{Action: "start", Selection: profiles.Selection{Profile: "secure", Services: r.Services}})
			if s := finish(t, c); s.Error != "" {
				t.Fatal(s.Error)
			}
			begin(t, c, r)
			s := finish(t, c)
			e.last.stopErr = nil
			if s.Error == "" || s.Plan != nil || s.Best != "" || s.AutoManaged {
				t.Fatalf("unverified commit: %+v", s)
			}
			if stage == "restore failed" {
				if s.Active != nil || !strings.Contains(s.Error, "profile unavailable") || !strings.Contains(s.Error, "неполные") {
					t.Fatalf("lost rollback error: %+v", s)
				}
			} else if s.Active == nil || s.Active.Profile != "secure" || !e.last.running() {
				t.Fatalf("lost prior profile: %+v", s)
			}
		})
	}
}

func TestFullSelectionBudget(t *testing.T) {
	r := request("tune")
	r.Services = []string{"youtube", "discord", "ai"}
	r.Symptoms = map[string]string{"youtube": "auto"}
	if tuneBudget(r) != 3*time.Minute {
		t.Fatal("ten concurrent requests must fit one wave")
	}
	r.Services = append(r.Services, "telegram", "github", "gitlab", "npm", "pypi", "cursor", "copilot", "steam", "epic", "gog")
	if tuneBudget(r) != 4*time.Minute {
		t.Fatal("select all")
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	c, _ := setup(t, System{})
	c.done, c.cancel, c.state.Busy = make(chan struct{}), cancel, "tune"
	c.run(ctx, r, nil)
	if s := finish(t, c); s.Error != largeTuneExpired || s.AutoManaged || s.Active != nil {
		t.Fatalf("unexpected timeout: %+v", s)
	}
	r.Symptoms["discord"] = "voice"
	if tuneBudget(r) != 5*time.Minute {
		t.Fatal("gateway should add a third wave")
	}
	r.Services = append([]string{"youtube", "discord", "chatgpt", "claude", "gemini", "studio", "perplexity"}, r.Services[3:]...)
	for _, id := range r.Services {
		r.Symptoms[id] = "app"
	}
	if tuneBudget(r) != 6*time.Minute {
		t.Fatal("diagnostics for all applications")
	}
	r.Repair = true
	if tuneBudget(r) != 3*time.Minute {
		t.Fatal("must not prolong background repair")
	}
}
