package runner

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeChild struct {
	exited chan error
	closed chan struct{}
}

func newFake() fakeChild {
	return fakeChild{make(chan error, 1), make(chan struct{})}
}

func (c fakeChild) wait() error {
	select {
	case err := <-c.exited:
		return err
	case <-c.closed:
		return errors.New("job closed")
	}
}

func (c fakeChild) closeJob() error {
	close(c.closed) // panics if cleanup runs twice
	return nil
}

func TestEarlyExit(t *testing.T) {
	for _, err := range []error{nil, errors.New("startup error")} {
		c := newFake()
		c.exited <- err
		p, got := supervise(t.Context(), c, time.Second)
		if p != nil || got == nil || (err != nil && !errors.Is(got, err)) {
			t.Fatalf("exit %v: got (%v, %v)", err, p, got)
		}
		select {
		case <-c.closed:
		default:
			t.Fatal("leaked job")
		}
	}
}

func TestCancelDuringStartup(t *testing.T) {
	c := newFake()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p, err := supervise(ctx, c, time.Second)
	if p != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("got (%v, %v)", p, err)
	}
	select {
	case <-c.closed:
	default:
		t.Fatal("leaked job")
	}
}

func TestConcurrentStop(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p, err := supervise(ctx, newFake(), 0)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case <-p.Done():
		t.Fatal("startup context must not own a running child")
	default:
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := p.Stop(); err != nil {
				t.Error(err)
			}
			select {
			case <-p.Done():
			default:
				t.Error("Stop returned before child exited")
			}
			if err := p.Err(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestExitAfterStartup(t *testing.T) {
	c := newFake()
	p, err := supervise(t.Context(), c, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("unexpected exit")
	c.exited <- failure
	select {
	case <-p.Done():
	case <-time.After(time.Second):
		t.Fatal("no exit signal")
	}
	if !errors.Is(p.Err(), failure) {
		t.Fatalf("lost exit status: %v", p.Err())
	}
	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}
}
