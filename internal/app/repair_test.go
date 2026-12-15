package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestRepairCannotReplaceHealthyRouteWithNetworkHistory(t *testing.T) {
	r := rememberedRequest()
	m := testMemory(t)
	cached := profiles.Selection{Profile: profiles.SmartBrowser, Services: r.Services, Routes: map[string]string{"youtube": "local", "discord": "secure"}}
	if err := m.save(r, State{Active: &cached}, paired(5, 100, 100), time.Now()); err != nil {
		t.Fatal(err)
	}
	// Start on a different network, where both direct routes are healthy.
	previousKey := r.NetworkKey
	r.NetworkKey = signature("different network")
	var e *engine
	c, e := setup(t, System{Memory: m, Probe: func(_ context.Context, s []string, n int) probe.Report {
		y := 100
		if r.Repair && current(e) == Direct {
			y = 0
		}
		return selectedSamples(n, y, 100, s)
	}})
	begin(t, c, r)
	if s := finish(t, c); !s.AutoManaged || s.Active != nil {
		t.Fatalf("first tune: %+v", s)
	}
	// Only YouTube broke. A repair without the desktop's optional Full flag
	// must not use a saved whole-network candidate to redirect Discord.
	r.NetworkKey, r.Repair = previousKey, true
	backgroundPair(t, c, &r)
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || s.Active == nil || s.Active.Route("youtube") != "local" || s.Active.Route("discord") != Direct || s.MemoryHit {
		t.Fatalf("repair replaced a healthy route: %+v", s)
	}
}

func TestRepairBlockedByPendingDNSCleanup(t *testing.T) {
	r := rememberedRequest()
	stale := errors.New("lease cleanup failed")
	var cleaned bool
	c, e := setup(t, System{
		Supported: true, SelectDNS: dnsPlan, CheckDNSPort: func() (string, error) { t.Error("probed port while rollback pending"); return "", nil },
		EnableDNS: func(catalog.Plan, string) (func() error, error) {
			return nil, &DNSCleanupError{Err: stale, Retry: func() error { cleaned = true; return nil }}
		},
		Probe: func(_ context.Context, _ []string, n int) probe.Report { return paired(n, 100, 100) },
	})
	begin(t, c, r)
	if s := finish(t, c); !s.AutoManaged {
		t.Fatalf("first tune: %+v", s)
	}
	begin(t, c, dnsRequest("windows", "google"))
	if s := finish(t, c); s.Error != stale.Error() {
		t.Fatalf("missing cleanup error: %+v", s)
	}
	begin(t, c, Request{Action: "dns-port"})
	if s := finish(t, c); !strings.Contains(s.Error, "DNS") {
		t.Fatalf("missing diagnostic: %+v", s)
	}
	r.Repair, r.Full = true, true
	launches := len(e.launches)
	if err := c.Start(r); err == nil {
		s := finish(t, c)
		t.Fatalf("background tune ran before DNS rollback: %v, state %+v", e.launches[launches:], s)
	}
	if cleaned {
		t.Fatal("repair changed DNS")
	}
	begin(t, c, Request{Action: "dns-off"})
	if s := finish(t, c); s.Error != "" || !cleaned {
		t.Fatalf("cleanup: %+v", s)
	}
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || !s.QuickCheck || len(e.launches) != launches {
		t.Fatalf("failed to resume health checks: %+v", s)
	}
}

func TestRepairLeavesIntermittentPolicyRepliesAlone(t *testing.T) {
	r := rememberedRequest()
	c, e := setup(t, System{Probe: func(_ context.Context, s []string, n int) probe.Report {
		report := selectedSamples(n, 90, 110, s)
		if r.Repair && s[0] == "youtube" {
			report.Results[0].Successes--
			report.Results[0].PolicyInterrupted = true
		}
		return report
	}})
	begin(t, c, r)
	if s := finish(t, c); !s.AutoManaged {
		t.Fatalf("first tune: %+v", s)
	}
	prior := len(e.launches)
	r.Repair = true
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || !s.QuickCheck || len(e.launches) != prior || s.Measurements[0].Results[0].Successes != 2 {
		t.Fatalf("treated a site challenge as connection loss: %+v", s)
	}
}
