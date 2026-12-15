package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
)

func TestCancelWhileReleasingWindowsDNS(t *testing.T) {
	c, e := setup(t, System{Supported: true, SelectDNS: dnsPlan, OptimizeDNS: networkPlan})
	var events []string
	c.sys.EnableDNS = func(p catalog.Plan, _ string) (func() error, error) {
		if _, ok := p["games"]; ok {
			events = append(events, "trial")
		} else {
			events = append(events, "old")
		}
		return func() error {
			if len(events) == 1 {
				if err := c.Start(Request{Action: "cancel"}); err != nil {
					t.Error(err)
				}
			}
			return nil
		}, nil
	}
	begin(t, c, dnsRequest("windows", "google"))
	old := finish(t, c).DNS
	begin(t, c, networkRequest("windows", "games"))
	if s := finish(t, c); s.Error != "" || !maps.Equal(s.DNS, old) || len(e.launches) != 0 || !slices.Equal(events, []string{"old", "old"}) {
		t.Fatalf("activated after cancel: %v, state %+v", events, s)
	}
}

func TestDNSProbeAndLeaseFailures(t *testing.T) {
	for _, stage := range []string{"before", "after", "release", "rollback", "cancel-install", "cancel-after"} {
		t.Run(stage, func(t *testing.T) {
			r := networkRequest("windows", "video")
			if stage == "cancel-after" {
				r = networkRequest("windows", "games")
			}
			var c *Controller
			live, attempted := false, false
			failRelease := stage == "release" || stage == "rollback"
			c, e := setup(t, System{Supported: true, SelectDNS: dnsPlan, OptimizeDNS: networkPlan,
				EnableDNS: func(p catalog.Plan, _ string) (func() error, error) {
					trial := len(p) > 1
					if trial {
						attempted = true
						if stage == "cancel-install" || stage == "cancel-after" {
							if err := c.Start(Request{Action: "cancel"}); err != nil {
								t.Error(err)
							}
							if stage == "cancel-install" {
								return nil, errors.New("apply failed")
							}
						}
					}
					live = trial
					return func() error {
						if failRelease && trial == (stage == "rollback") {
							failRelease = false
							return errors.New("release failed")
						}
						live = false
						return nil
					}, nil
				},
				Probe: func(_ context.Context, _ []string, n int) probe.Report {
					if stage == "before" || stage == "after" && live {
						return probe.Report{}
					}
					if live {
						return paired(n, 0, 100)
					}
					return paired(n, 100, 100)
				}})
			begin(t, c, dnsRequest("windows", "google"))
			old := finish(t, c).DNS
			begin(t, c, r)
			s := finish(t, c)
			if attempted != (stage != "before" && stage != "release") || len(e.launches) != 0 || s.Scope != "windows" {
				t.Fatalf("trial=%v, launches=%v, state=%+v", attempted, e.launches, s)
			}
			if (s.Error == "") != strings.HasPrefix(stage, "cancel") || live != (stage == "rollback") || maps.Equal(s.DNS, old) == live {
				t.Fatalf("rollback mismatch: active trial=%v, state %+v", live, s)
			}
			if (stage == "release" || stage == "rollback") && !strings.Contains(s.Error, "release failed") {
				t.Fatalf("missing release failure: %+v", s)
			}
		})
	}
}

func TestAutomaticDNSStaysWithinRepairSet(t *testing.T) {
	r := networkRequest("browser", "chat", "video", "games")
	r.NetworkKey = signature("test")
	var calls, activations int
	c, _ := setup(t, System{
		EnableDNS: func(p catalog.Plan, _ string) (func() error, error) {
			activations++
			return func() error { return nil }, nil
		},
		OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
			calls++
			if r.Repair && !maps.Equal(choices, map[string]string{"video": "auto"}) {
				t.Errorf("retested unrelated categories: %v", choices)
			}
			return networkPlan(ctx, choices)
		},
		Probe: func(_ context.Context, s []string, n int) probe.Report {
			if r.Repair {
				return selectedSamples(n, 0, 100, s)
			}
			return paired(n, 100, 100)
		}})
	begin(t, c, r)
	first := finish(t, c)
	r.Repair = true
	backgroundPair(t, c, &r)
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || calls != 2 || activations != 1 || !maps.Equal(first.DNS, s.DNS) {
		t.Fatalf("unnecessary DNS changes: calls=%d, activations=%d state=%+v", calls, activations, s)
	}
}

func TestDNSHistoryHintRequiresFreshValidation(t *testing.T) {
	r := networkRequest("browser", "video")
	r.NetworkKey = signature("test")
	m := testMemory(t)
	cached := catalog.Plan{"video": {Provider: "google", Backup: "quad9"}}
	if err := m.save(r, State{DNS: cached}, paired(3, 120, 110), time.Now()); err != nil {
		t.Fatal(err)
	}
	c, _ := setup(t, System{Memory: m, OptimizeDNS: networkPlan,
		EnableDNS: func(catalog.Plan, string) (func() error, error) { return func() error { return nil }, nil },
		Probe:     func(_ context.Context, _ []string, n int) probe.Report { return paired(n, 120, 110) }})
	begin(t, c, r)
	s := finish(t, c)
	if s.Error != "" || s.MemoryHit || s.DNS["video"].Provider != "cloudflare" {
		t.Fatalf("stale provider accepted: %+v", s)
	}
	if !sameProviders(s.DNS, m.lookup(r, time.Now()).DNS) || sameProviders(s.DNS, cached) {
		t.Fatal("history did not keep revalidated provider")
	}
}

func TestDNSProfileFallbackReportsProbeFailure(t *testing.T) {
	c, _ := setup(t, System{Proxy: true, OptimizeDNS: networkPlan, EnableDNS: func(catalog.Plan, string) (func() error, error) {
		t.Error("applied DNS despite proxy")
		return nil, nil
	},
		Probe: func(context.Context, []string, int) probe.Report { return probe.Report{} }})
	r := networkRequest("browser", "chat")
	begin(t, c, r)
	if s := finish(t, c); s.Error == "" || s.DNS != nil || s.Message != "" {
		t.Fatalf("bad fallback: %+v", s)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.optimizeNetwork(ctx, r, nil, &tuneTrial{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}
