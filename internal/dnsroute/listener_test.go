package dnsroute

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

// Exercise actual local sockets. A temporary read/accept error used to
// leave an apparently active listener that never answered another query.
func TestListenerRecoversAfterTemporaryErrors(t *testing.T) {
	s, err := listen(0, nil, func(string) Route { return Route{} })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	expired := time.Now().Add(-time.Second)
	deadlines := func(deadline time.Time) {
		t.Helper()
		if err := s.tcp.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		if err := s.udp.SetReadDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}
	deadlines(expired)
	time.Sleep(40 * time.Millisecond)
	deadlines(time.Time{})
	checkRefused(t, "udp4", s.Addr().String())
	checkRefused(t, "tcp4", s.Addr().String())
}

func TestListenerRetryStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var delay time.Duration
		err := errors.New("temporary receive error")
		for _, want := range []time.Duration{10, 20, 40, 80, 160, 320, 640, 1000, 1000} {
			start := time.Now()
			if !retryListener(ctx, err, &delay) || time.Since(start) != want*time.Millisecond {
				t.Fatal(delay, want)
			}
		}
		start := time.Now()
		if retryListener(ctx, net.ErrClosed, &delay) || time.Since(start) != 0 {
			t.Fatal("closed listener retried")
		}
		go func() { time.Sleep(2 * time.Millisecond); cancel() }()
		if retryListener(ctx, err, &delay) || time.Since(start) != 2*time.Millisecond {
			t.Fatal("retry delayed shutdown")
		}
	})
}
