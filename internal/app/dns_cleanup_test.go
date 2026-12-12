package app

import (
	"errors"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
)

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
