package runner

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

func TestStartRefusesCancelledOrMissingEngine(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir := t.TempDir()
	if p, err := Start(ctx, dir, nil); p != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled startup returned (%v,%v)", p, err)
	}
	if p, err := Start(t.Context(), dir, nil); p != nil || err == nil {
		t.Fatalf("startup with no engine returned (%v,%v)", p, err)
	}
	if runtime.GOOS != "windows" && IsAdmin() {
		t.Fatal("system mode available outside Windows")
	}
}

// A job handle can close before the kernel confirms process termination.
type delayedChild struct {
	exit     chan error
	closed   chan struct{}
	closeErr error
}

func (c delayedChild) wait() error { return <-c.exit }
func (c delayedChild) closeJob() error {
	close(c.closed)
	return c.closeErr
}

func TestStopTimeoutAndLateExit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := delayedChild{exit: make(chan error), closed: make(chan struct{})}
		p, err := supervise(t.Context(), c, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if err := p.Stop(); err == nil || time.Since(start) != 5*time.Second {
			t.Fatalf("unconfirmed stop returned %v after %v", err, time.Since(start))
		}
		select {
		case <-p.Done():
			t.Fatal("process reported as gone after timeout")
		default:
		}
		c.exit <- errors.New("late exit")
		if err := p.Stop(); err != nil || p.Err() != nil {
			t.Fatalf("late stop was treated as a crash: %v / %v", err, p.Err())
		}
	})
}

func TestCleanupFailureSurvivesProcessExit(t *testing.T) {
	cleanup := errors.New("cannot close job")
	for _, early := range []bool{false, true} {
		c := delayedChild{exit: make(chan error, 1), closed: make(chan struct{}), closeErr: cleanup}
		var got error
		if early {
			c.exit <- ErrDLLInit
			p, err := supervise(t.Context(), c, time.Second)
			if p != nil {
				t.Fatal("exited process returned as running")
			}
			got = err
		} else {
			p, err := supervise(t.Context(), c, 0)
			if err != nil {
				t.Fatal(err)
			}
			c.exit <- ErrDLLInit
			<-p.Done()
			got = p.Err()
			if !errors.Is(p.Stop(), cleanup) {
				t.Error("stop lost cleanup failure")
			}
		}
		if !errors.Is(got, ErrDLLInit) || !errors.Is(got, cleanup) || got == ErrDLLInit {
			t.Errorf("early=%v: must preserve both errors and prevent automatic DLL retry, got %v", early, got)
		}
	}
}
