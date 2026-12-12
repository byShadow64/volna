package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
)

func TestStopAndCloseRetryPendingDNSCleanup(t *testing.T) {
	for _, action := range []string{"stop", "close"} {
		t.Run(action, func(t *testing.T) {
			retries, disables := 0, 0
			stale := errors.New("stale rules")
			sys := dnsSystem(func() error { disables++; return nil })
			sys.StartupError = stale.Error()
			sys.RetryDNSCleanup = func() error {
				retries++
				if retries == 1 {
					return stale
				}
				return nil
			}
			c, e := setup(t, sys)
			startOriginal(t, c)
			begin(t, c, dnsRequest("browser", "google"))
			finish(t, c)
			if action == "stop" {
				begin(t, c, request("stop"))
				if s := finish(t, c); s.Error != stale.Error() || s.Message != "" {
					t.Fatal(s)
				}
			} else if err := c.Close(); !errors.Is(err, stale) {
				t.Fatal(err)
			}
			if s := c.Snapshot(); s.DNS != nil || s.Active != nil || e.last.running() || disables != 1 || retries != 1 {
				t.Fatalf("partial cleanup: %+v, disables=%d retries=%d", s, disables, retries)
			}
			if action == "stop" {
				begin(t, c, request("stop"))
				if s := finish(t, c); s.Error != "" || retries != 2 {
					t.Fatalf("retry: %+v retries=%d", s, retries)
				}
			}
			if err := c.Close(); err != nil || retries != 2 || disables != 1 {
				t.Fatalf("close: %v, retries=%d disables=%d", err, retries, disables)
			}
		})
	}
}

func TestCloseJoinsRunningStop(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	attempts := 0
	dnsErr := errors.New("DNS rollback failed")
	c, e := setup(t, dnsSystem(func() error {
		attempts++
		if attempts == 1 {
			close(started)
			<-release
			return dnsErr
		}
		return nil
	}))
	startOriginal(t, c)
	begin(t, c, dnsRequest("windows", "google"))
	finish(t, c)
	profileErr := errors.New("profile timeout")
	e.last.stopErr = profileErr
	begin(t, c, request("stop"))
	wait(t, started)
	// Observe Close cancelling the running worker without depending on timing.
	closing, signal := context.WithCancel(t.Context())
	c.mu.Lock()
	cancel := c.cancel
	c.cancel = func() { cancel(); signal() }
	c.mu.Unlock()
	result := make(chan error, 1)
	go func() { result <- c.Close() }()
	wait(t, closing.Done())
	close(release)
	err := <-result
	e.last.stopErr = nil
	s := c.Snapshot()
	if attempts != 1 || !errors.Is(err, profileErr) || !errors.Is(err, dnsErr) || s.Message != "" ||
		!strings.Contains(s.Error, profileErr.Error()) || !strings.Contains(s.Error, dnsErr.Error()) {
		t.Fatalf("overlapping stop/close: %v, attempts=%d state=%+v", err, attempts, s)
	}
}

func TestStartupDNSCleanupRetry(t *testing.T) {
	const warning = "startup cleanup failed"
	retries, starts, stops := 0, 0, 0
	c, _ := setup(t, System{
		Supported: true, StartupError: warning, SelectDNS: dnsPlan,
		RetryDNSCleanup: func() error {
			retries++
			if retries == 1 {
				return errors.New("still busy")
			}
			return nil
		},
		EnableDNS: func(_ catalog.Plan, scope string) (func() error, error) {
			if scope == "windows" && retries != 2 {
				t.Error("attempted to enable Windows DNS without confirming cleanup")
			}
			starts++
			return func() error { stops++; return nil }, nil
		},
	})
	if s := c.Snapshot(); s.Error != warning || !s.Ready || !s.Supported {
		t.Fatalf("missing warning or unavailable engine: %+v", s)
	}
	startOriginal(t, c)
	preview := dnsRequest("windows", "google")
	preview.Action = "dns-test"
	begin(t, c, preview)
	if s := finish(t, c); s.Error != "" || s.Preview == nil {
		t.Fatalf("preview unavailable: %+v", s)
	}
	begin(t, c, dnsRequest("browser", "google"))
	if s := finish(t, c); s.Error != "" || s.Scope != "browser" || retries != 0 {
		t.Fatalf("unrelated operation triggered cleanup: %+v retries=%d", s, retries)
	}
	begin(t, c, dnsRequest("windows", "quad9"))
	s := finish(t, c)
	requireOriginal(t, s)
	if s.Error != "still busy" || s.Scope != "browser" || retries != 1 || starts != 1 || stops != 0 {
		t.Fatalf("failed retry disturbed working DNS: %+v retries=%d starts=%d stops=%d", s, retries, starts, stops)
	}
	for _, provider := range []string{"quad9", "cloudflare"} {
		begin(t, c, dnsRequest("windows", provider))
		s = finish(t, c)
		requireOriginal(t, s)
		if s.Error != "" || s.Scope != "windows" || s.DNS["ai"].Provider != provider || retries != 2 {
			t.Fatalf("recovery failed or cleanup ran with an active lease: %+v retries=%d", s, retries)
		}
	}
}

func TestCancelDNSCleanupRetry(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	c, _ := setup(t, System{
		Supported: true, StartupError: "startup cleanup failed", SelectDNS: dnsPlan,
		RetryDNSCleanup: func() error {
			close(entered)
			<-release
			return nil
		},
		EnableDNS: func(catalog.Plan, string) (func() error, error) {
			t.Error("unexpected activation after cancellation")
			return nil, errors.New("unexpected activation")
		},
	})
	begin(t, c, dnsRequest("windows", "quad9"))
	wait(t, entered)
	begin(t, c, Request{Action: "cancel"})
	close(release)
	if s := finish(t, c); s.Error != "" || s.Scope != "" || len(s.DNS) != 0 {
		t.Fatalf("unexpected state after cancellation: %+v", s)
	}
}

func TestWindowsTunePendingRollback(t *testing.T) {
	for _, mode := range []string{"initial", "replacement", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			failed := errors.New("installation failed")
			stale := errors.New("rules still present")
			entered, resume := make(chan struct{}), make(chan struct{})
			retries, installs, searches := 0, 0, 0
			c, e := setup(t, System{
				Supported: true, SelectDNS: dnsPlan,
				OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
					searches++
					return networkPlan(ctx, choices)
				},
				EnableDNS: func(plan catalog.Plan, scope string) (func() error, error) {
					installs++
					if plan["games"].Provider == "" {
						return func() error { return nil }, nil
					}
					if mode == "cancel" {
						close(entered)
						<-resume
					}
					return nil, errors.Join(failed, &DNSCleanupError{Err: stale, Retry: func() error {
						retries++
						if retries == 1 {
							return stale
						}
						return nil
					}})
				},
				Probe: func(context.Context, []string, int) probe.Report {
					t.Error("profile tests started with unconfirmed rollback")
					return paired(3, 100, 100)
				},
			})
			startOriginal(t, c)
			want := 1
			if mode == "replacement" {
				begin(t, c, dnsRequest("windows", "google"))
				finish(t, c)
				want++
			}
			begin(t, c, networkRequest("windows", "games"))
			if mode == "cancel" {
				wait(t, entered)
				begin(t, c, Request{Action: "cancel"})
				close(resume)
			}
			s := finish(t, c)
			requireOriginal(t, s)
			if !strings.Contains(s.Error, failed.Error()) || !strings.Contains(s.Error, stale.Error()) ||
				s.DNS != nil || s.Scope != "" || s.Message != "" || len(e.launches) != 1 || retries != 0 || installs != want {
				t.Fatalf("unsafe fallback or hidden cleanup error: %+v, retries=%d installs=%d", s, retries, installs)
			}
			begin(t, c, networkRequest("windows", "dev"))
			if s = finish(t, c); s.Error != stale.Error() || retries != 1 || installs != want || searches != 1 {
				t.Fatalf("cleanup did not block tuning: %+v, retries=%d installs=%d searches=%d", s, retries, installs, searches)
			}
			begin(t, c, dnsRequest("windows", "quad9"))
			if s = finish(t, c); s.Error != "" || s.Scope != "windows" || retries != 2 || installs != want+1 {
				t.Fatalf("failed to resume after cleanup: %+v, retries=%d installs=%d", s, retries, installs)
			}
			if err := c.Close(); err != nil || retries != 2 {
				t.Fatalf("repeated cleanup with an active lease: %v, retries=%d", err, retries)
			}
		})
	}
}

func TestWindowsApplyPendingRollback(t *testing.T) {
	for _, action := range []string{"stop", "dns-off", "close"} {
		t.Run(action, func(t *testing.T) {
			retries, installs := 0, 0
			stale := errors.New("cleanup failed")
			c, _ := setup(t, System{
				Supported: true, SelectDNS: dnsPlan,
				EnableDNS: func(_ catalog.Plan, scope string) (func() error, error) {
					installs++
					if scope == "browser" {
						return func() error { return nil }, nil
					}
					return nil, &DNSCleanupError{Err: stale, Retry: func() error {
						retries++
						if retries == 1 {
							return stale
						}
						return nil
					}}
				},
			})
			begin(t, c, dnsRequest("browser", "google"))
			finish(t, c)
			begin(t, c, dnsRequest("windows", "quad9"))
			s := finish(t, c)
			if s.Error != stale.Error() || s.Scope != "browser" || s.DNS["ai"].Provider != "google" || retries != 0 || installs != 3 {
				t.Fatalf("browser DNS not restored: %+v, retries=%d installs=%d", s, retries, installs)
			}
			if action == "close" {
				if err := c.Close(); !errors.Is(err, stale) {
					t.Fatalf("unreported close failure: %v", err)
				}
			} else {
				begin(t, c, Request{Action: action})
				if s = finish(t, c); s.Error != stale.Error() || s.Message != "" {
					t.Fatalf("unreported cleanup failure: %+v", s)
				}
			}
			if s = c.Snapshot(); retries != 1 || s.DNS != nil || s.Scope != "" {
				t.Fatalf("pending cleanup not attempted: %+v, retries=%d", s, retries)
			}
			if err := c.Close(); err != nil || retries != 2 {
				t.Fatalf("retry on close: %v, retries=%d", err, retries)
			}
		})
	}
}

func TestEngineExitDoesNotHideDNSCleanupError(t *testing.T) {
	for _, recover := range []bool{false, true} {
		t.Run(map[bool]string{true: "restart", false: "exit"}[recover], func(t *testing.T) {
			var e *engine
			attempts := 0
			sys := dnsSystem(func() error {
				attempts++
				if attempts == 1 {
					e.last.exitErr = errors.New("engine crashed")
					close(e.last.done)
					return errors.New("DNS cleanup failed")
				}
				return nil
			})
			sys.Recover = recover
			c, e := setup(t, sys)
			startOriginal(t, c)
			begin(t, c, dnsRequest("windows", "google"))
			finish(t, c)
			begin(t, c, Request{Action: "dns-off"})
			c.mu.Lock()
			done := c.done
			c.mu.Unlock()
			wait(t, done)
			s := c.Snapshot()
			if s.Busy == "recover" {
				s = finish(t, c)
			}
			if !strings.Contains(s.Error, "DNS cleanup failed") || s.Message != "" ||
				(s.Active != nil) != recover || s.Scope != "windows" || attempts != 1 {
				t.Fatalf("cleanup failure lost during engine exit: %+v", s)
			}
			begin(t, c, Request{Action: "stop"})
			if s = finish(t, c); s.Error != "" || s.Scope != "" || attempts != 2 {
				t.Fatalf("cleanup retry failed: %+v", s)
			}
		})
	}
}
