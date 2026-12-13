// Package runner owns exactly one engine process per launch.
package runner

import (
	"context"
	"errors"
	"sync"
	"time"
)

type child interface {
	wait() error
	closeJob() error
}

// Process owns a private Windows job. It must not be copied.
type Process struct {
	child   child
	done    chan struct{}
	once    sync.Once
	exitErr error
	stopErr error
}

// Start launches the verified engine in dir. The context governs startup only.
// The grace period catches immediate failures, not network readiness.
func Start(ctx context.Context, dir string, args []string) (*Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c, err := launch(dir, args)
	if err != nil {
		return nil, err
	}
	return supervise(ctx, c, 900*time.Millisecond)
}

func supervise(ctx context.Context, c child, grace time.Duration) (*Process, error) {
	p := &Process{child: c, done: make(chan struct{})}
	go func() {
		err := c.wait()
		if err == nil {
			err = errors.New("Движок неожиданно завершил работу")
		}
		p.finish(err)
		close(p.done)
	}()
	select {
	case <-p.done:
	case <-ctx.Done():
	case <-time.After(grace):
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, p.Stop())
	}
	select {
	case <-p.done:
		return nil, p.Err()
	default:
		return p, nil
	}
}

// Whichever comes first, an explicit stop or an unexpected exit, owns cleanup.
func (p *Process) finish(err error) {
	p.once.Do(func() {
		p.exitErr = err
		p.stopErr = p.child.closeJob()
		// Preserve cleanup errors even for exits after the startup window.
		// Keep the bare DLL error eligible for retry only on clean teardown.
		if p.stopErr != nil {
			p.exitErr = errors.Join(err, p.stopErr)
		}
	})
}

// Stop is safe to call concurrently or after exit. Don't start a replacement
// until Windows has confirmed that this process is gone.
func (p *Process) Stop() error {
	p.finish(nil)
	if p.stopErr != nil {
		return p.stopErr
	}
	select {
	case <-p.done:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("Windows не подтвердила остановку движка за 5 секунд")
	}
}

// Done is closed after the engine exits.
func (p *Process) Done() <-chan struct{} { return p.done }

// Err reports exit and cleanup errors. It is nil before Done or after a clean stop.
func (p *Process) Err() error {
	select {
	case <-p.done:
		return p.exitErr
	default:
		return nil
	}
}
