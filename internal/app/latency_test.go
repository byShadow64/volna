package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestLatencyMedianAndFreshConfirmation(t *testing.T) {
	var w latencyWatch
	network := 12
	now := time.Unix(100, 0)
	observe := func(report probe.Report, want int) {
		t.Helper()
		now = now.Add(15 * time.Second)
		if got := w.observe(network, report, now); got != want {
			t.Fatalf("slow checks = %d, want %d", got, want)
		}
	}
	for i := range 10 {
		observe(paired(1, 100+i%2, 300), 0)
	}
	// Both thresholds are required. The baseline uses up to seven values.
	observe(paired(1, 249, 599), 0)
	if len(w.rows[healthTarget{"youtube", "www.youtube.com"}].history) != 7 {
		t.Fatal("unbounded history")
	}
	slow := paired(1, 251, 600)
	observe(slow, 1)
	observe(paired(1, 90, 280), 0)
	for i := 1; i <= 3; i++ {
		observe(slow, i)
		if v := w.confirmed(&network, paired(3, 260, 650), now); (i == 3) != slices.Equal(v, []string{"youtube", "discord"}) {
			t.Fatalf("%d confirmations gave %v", i, v)
		}
	}
	if rows := w.confirmed(&network, paired(3, 260, 305), now); !slices.Equal(rows, []string{"youtube"}) {
		t.Fatalf("recovered service changed: %v", rows)
	}
	duplicate := paired(3, 260, 650)
	duplicate.Results[1].Service = "youtube"
	if rows := w.confirmed(&network, duplicate, now); !slices.Equal(rows, []string{"youtube"}) {
		t.Fatalf("wrong service selected: %v", rows)
	}
	other := network + 1
	fresh := paired(3, 260, 650)
	if len(w.confirmed(&network, slow, now)) != 0 || len(w.confirmed(&network, paired(3, 150, 300), now)) != 0 ||
		len(w.confirmed(&other, fresh, now)) != 0 || len(w.confirmed(nil, fresh, now)) != 0 ||
		len(w.confirmed(&network, fresh, now.Add(-time.Second))) != 0 ||
		len(w.confirmed(&network, fresh, now.Add(91*time.Second))) != 0 {
		t.Fatal("accepted a stale, unconfirmed or unrelated measurement")
	}
	now = now.Add(2 * time.Minute)
	observe(slow, 1)
	now = now.Add(21 * time.Minute)
	observe(slow, 0)
	// Network changes discard even the baseline. Unproven links need three
	// healthy samples before a slowdown becomes actionable.
	network++
	observe(paired(1, 100, 100), 0)
	observe(paired(1, 100, 100), 0)
	observe(slow, 0)
	observe(slow, 1)
}

func TestLatencyInterruptedServiceAndHostBoundaries(t *testing.T) {
	n, now := 4, time.Now()
	for _, problem := range []string{"challenge", "region", "login", "tls", "cancelled", "network"} {
		t.Run(problem, func(t *testing.T) {
			var w latencyWatch
			w.observe(n, paired(3, 100, 100), now)
			for range 3 {
				w.observe(n, paired(1, 400, 100), now)
			}
			sample := paired(3, 400, 100)
			sample.Results[0].Host = "i.ytimg.com"
			if v := w.confirmed(&n, sample, now); len(v) > 0 {
				t.Fatal("host mismatch accepted")
			}
			sample.Results[0].Host = "www.youtube.com"
			sample.Results = append(sample.Results, probe.Result{Service: "youtube", Host: "i.ytimg.com", Attempts: 3, Problem: problem})
			if v := w.confirmed(&n, sample, now); len(v) > 0 {
				t.Fatalf("ignored %s on sibling endpoint", problem)
			}
			if w.observe(n, sample, now) != 0 || w.observe(n, paired(1, 400, 100), now) != 0 {
				t.Fatal("retained old streak")
			}
		})
	}
	var w latencyWatch
	sample := paired(3, 100, 100)
	sample.Results[0].PolicyInterrupted = true
	w.observe(n, sample, now)
	if w.observe(n, paired(1, 400, 100), now) != 0 {
		t.Fatal("used interrupted sample as a reference")
	}
}

func TestSlowAutomaticConnection(t *testing.T) {
	for _, scenario := range []string{"improved", "spike cleared", "network changed", "no gain", "verification slower", "manual probe"} {
		t.Run(scenario, func(t *testing.T) {
			var e *engine
			var dnsChecks int
			slow := false
			c, e := setup(t, System{
				OptimizeDNS: func(context.Context, map[string]string) (catalog.Plan, error) {
					dnsChecks++
					return catalog.Plan{}, nil
				},
				EnableDNS: func(catalog.Plan, string) (func() error, error) {
					t.Error("latency repair changed DNS")
					return nil, nil
				},
				Probe: func(_ context.Context, s []string, n int) probe.Report {
					ms := 100
					if slow {
						switch current(e) {
						case Direct:
							ms = 450
						case profiles.SmartBrowser:
							if scenario == "verification slower" {
								ms = 600
							}
						default:
							if !slices.Equal(s, []string{"youtube"}) {
								t.Errorf("re-screened healthy routes: %v", s)
							}
							if scenario == "no gain" {
								ms = 425
							}
						}
					}
					return selectedSamples(n, ms, 100, s)
				},
			})
			r := rememberedRequest()
			r.DNS, r.Scope = map[string]string{"video": "auto", "chat": "auto"}, "browser"
			begin(t, c, r)
			if s := finish(t, c); s.Error != "" || !s.AutoManaged || s.Active != nil || dnsChecks != 1 {
				t.Fatalf("initial tune: %+v", s)
			}
			previous := len(e.launches)
			slow = true
			check := Request{Action: "check", Selection: r.Selection, Network: r.Network}
			for i := 1; i <= 3; i++ {
				begin(t, c, check)
				if s := finish(t, c); s.SlowChecks != i || s.Error != "" || len(e.launches) != previous {
					t.Fatalf("health check %d: %+v", i, s)
				}
			}
			switch scenario {
			case "spike cleared":
				slow = false
			case "network changed":
				r.Network = new(*r.Network + 1)
			case "manual probe":
				check.Network = nil
				begin(t, c, check)
				if s := finish(t, c); s.SlowChecks != 0 {
					t.Fatal("manual probe counted as automatic evidence")
				}
			}
			r.Repair = true
			begin(t, c, r)
			s := finish(t, c)
			if s.Error != "" || !s.AutoManaged || s.SlowChecks != 0 || dnsChecks != 1 {
				t.Fatalf("repair state: %+v, DNS count %d", s, dnsChecks)
			}
			switch scenario {
			case "improved":
				if s.Active == nil || s.Active.Route("youtube") != "local" || s.Active.Route("discord") != Direct {
					t.Fatalf("wrong repair scope: %+v", s.Active)
				}
			case "no gain", "verification slower":
				if s.Active != nil || s.QuickCheck || len(e.launches) == previous {
					t.Fatalf("unproven switch: %+v", s)
				}
			default:
				if s.Active != nil || !s.QuickCheck || len(e.launches) != previous {
					t.Fatalf("unnecessary interruption: %+v", s)
				}
			}
		})
	}
}

func TestSlowActiveSessionProtectsStableRoutes(t *testing.T) {
	// Start with an automatic profile that is substantially faster than the
	// direct path for both services. Only the YouTube route later slows down.
	var e *engine
	slow := false
	var live profiles.Selection
	c, e := setup(t, System{Probe: func(_ context.Context, s []string, n int) probe.Report {
		yt, discord := 650, 650
		switch current(e) {
		case "local":
			yt, discord = 85, 90
		case "secure":
			yt, discord = 110, 130
		case profiles.SmartBrowser:
			if live.Route("discord") != "local" {
				t.Errorf("screening replaced a healthy route: %v", live)
			}
			yt, discord = 85, 90
			if slow && live.Route("youtube") == "local" {
				yt = 405
			}
			if live.Route("youtube") == "secure" {
				yt = 110
			}
		}
		return selectedSamples(n, yt, discord, s)
	}})
	e.onLaunch = func(_ context.Context, sel profiles.Selection) error { live = sel; return nil }
	r := rememberedRequest()
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || s.Active == nil || s.Active.Route("youtube") != "local" || s.Active.Route("discord") != "local" {
		t.Fatalf("first tune: %+v", s)
	}
	slow = true
	for i := 1; i <= 3; i++ {
		begin(t, c, Request{Action: "check", Selection: r.Selection, Network: r.Network})
		if s := finish(t, c); s.SlowChecks != i {
			t.Fatalf("missing degraded observation %d, got %+v", i, s)
		}
	}
	r.Repair = true
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || s.Active == nil || s.Active.Route("youtube") != "secure" || s.Active.Route("discord") != "local" {
		t.Fatalf("unexpected repair result: %+v", s)
	}
}
