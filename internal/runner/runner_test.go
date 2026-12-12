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

func TestInitRetryIsBounded(t *testing.T) {
	other := errors.New("other error")
	for _, tc := range []struct {
		name    string
		results []error
		want    error
	}{
		{"normal", []error{nil}, nil},
		{"transient", []error{ErrDLLInit, nil}, nil},
		{"late recovery", []error{ErrDLLInit, ErrDLLInit, nil}, nil},
		{"persistent", []error{ErrDLLInit, ErrDLLInit, ErrDLLInit}, ErrDLLInit},
		{"new failure", []error{ErrDLLInit, other}, other},
		{"other", []error{other}, other},
		{"failed cleanup", []error{errors.Join(ErrDLLInit, other)}, other},
		{"retry cleanup failed", []error{ErrDLLInit, errors.Join(ErrDLLInit, other)}, other},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			n := 0
			err := WithInitRetry(t.Context(), func() error {
				if n == len(tc.results) {
					t.Fatal("unexpected extra launch")
				}
				n++
				return tc.results[n-1]
			})
			if n != len(tc.results) || !errors.Is(err, tc.want) {
				t.Fatalf("calls=%d, error=%v", n, err)
			}
		})
	}
}

func TestCancelAfterSecondInitFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	n := 0
	err := WithInitRetry(ctx, func() error {
		n++
		if n == 2 {
			cancel()
		}
		return ErrDLLInit
	})
	if !errors.Is(err, context.Canceled) || n != 2 {
		t.Fatalf("calls=%d, error=%v", n, err)
	}
}

func TestCancelInitRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	n := 0
	launch := func() error {
		n++
		cancel()
		return ErrDLLInit
	}
	for range 2 {
		if !errors.Is(WithInitRetry(ctx, launch), context.Canceled) || n != 1 {
			t.Fatal("cancellation did not prevent launch")
		}
	}
}
