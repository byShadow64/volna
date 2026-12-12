package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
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
