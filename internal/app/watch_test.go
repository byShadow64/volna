package app

import (
	"context"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/probe"
)

func backgroundCheck(t *testing.T, c *Controller, r *Request) State {
	t.Helper()
	if r.Network == nil {
		r.Network = new(int)
	}
	begin(t, c, Request{Action: "check", Network: r.Network, Selection: r.Selection})
	s := finish(t, c)
	if s.Error != "" {
		t.Fatal(s.Error)
	}
	return s
}

func backgroundPair(t *testing.T, c *Controller, r *Request) {
	t.Helper()
	for range 2 {
		backgroundCheck(t, c, r)
	}
}

func TestRepairRequiresSameEndpointTwice(t *testing.T) {
	for _, scenario := range []string{"different service", "different host", "single miss", "stale", "healthy once"} {
		t.Run(scenario, func(t *testing.T) {
			r := rememberedRequest()
			phase := 0
			c, e := setup(t, System{Probe: func(_ context.Context, s []string, n int) probe.Report {
				y, d := 100, 110
				if phase > 0 {
					y = 0
				}
				if phase == 2 && scenario == "different service" {
					y, d = 100, 0
				}
				report := selectedSamples(n, y, d, s)
				for i, row := range report.Results {
					if !row.OK {
						report.Results[i].Problem = "timeout"
					}
					if phase == 2 && scenario == "different host" && row.Service == "youtube" {
						report.Results[i].Host = "i.ytimg.com"
					}
				}
				return report
			}})
			begin(t, c, r)
			if s := finish(t, c); !s.AutoManaged || s.Error != "" {
				t.Fatal(s.Error)
			}
			phase = 1
			backgroundCheck(t, c, &r)
			if scenario != "single miss" {
				backgroundCheck(t, c, &r)
			}
			if scenario == "healthy once" {
				phase = 0
				backgroundCheck(t, c, &r)
			}
			if scenario == "stale" {
				c.latency.at = time.Now().Add(-slowWindow - time.Second)
			}
			phase = 2
			prev := len(e.launches)
			r.Repair = true
			begin(t, c, r)
			s := finish(t, c)
			if !s.QuickCheck || !s.AutoManaged || s.Error != "" || len(e.launches) != prev {
				t.Fatalf("unconfirmed change, quick=%v launches=%d err=%q", s.QuickCheck, len(e.launches)-prev, s.Error)
			}
		})
	}
}

func TestAlternatingTransportFailures(t *testing.T) {
	for _, scenario := range []string{"confirmed", "transient", "blocked", "challenge", "handover", "gap", "backwards", "sibling policy", "manual", "ambiguous"} {
		t.Run(scenario, func(t *testing.T) {
			var w latencyWatch
			now := time.Now()
			network := 3
			for i := range 5 {
				report := paired(1, 100, 120)
				if i%2 == 0 {
					report = paired(1, 0, 120)
					report.Results[0].Problem = []string{"timeout", "dns", "network"}[i/2]
				}
				if i == 2 {
					switch scenario {
					case "blocked", "challenge":
						report.Results[0].Problem = scenario
					case "handover":
						network++
					case "gap":
						now = now.Add(slowWindow)
					case "backwards":
						now = now.Add(-40 * time.Second)
					case "sibling policy":
						report.Results = append(report.Results, probe.Result{Service: "youtube", Host: "i.ytimg.com", Attempts: 1, Problem: "region"})
					case "manual":
						w = latencyWatch{}
					case "ambiguous":
						report.Results[0].PolicyInterrupted = true
					}
				}
				w.observe(network, report, now)
				if want := i == 4 && (scenario == "confirmed" || scenario == "transient"); w.intermittent != want {
					t.Fatalf("observation %d: unexpected intermittent flag %v", i, w.intermittent)
				}
				now = now.Add(20 * time.Second)
			}
			sample := paired(3, 110, 0)
			sample.Results[0].Successes = 1
			if scenario == "transient" {
				sample.Results[0].Successes = 2
			}
			services := []string{"youtube", "discord"}
			got := w.confirmedFailures(&network, sample, services, now)
			if scenario == "confirmed" {
				if len(got) != 1 || got[0] != "youtube" {
					t.Fatalf("expected isolated recovery, got %v", got)
				}
			} else if len(got) != 0 {
				t.Fatalf("unexpected recovery %v", got)
			}
		})
	}
}

func TestIntermittentRecoveryNeedsIndependentConfirmation(t *testing.T) {
	for _, confirmed := range []bool{false, true} {
		r := rememberedRequest()
		phase := 0
		c, e := setup(t, System{Probe: func(_ context.Context, s []string, n int) probe.Report {
			y := 100
			if n == 1 && phase%2 == 1 || n == 3 && phase == 5 && confirmed {
				y = 0
			}
			report := selectedSamples(n, y, 120, s)
			for i, row := range report.Results {
				if !row.OK {
					report.Results[i].Problem = "timeout"
				}
			}
			if n == 3 && phase == 5 {
				phase++
			}
			return report
		}})
		begin(t, c, r)
		if s := finish(t, c); !s.AutoManaged || s.Error != "" {
			t.Fatal(s.Error)
		}
		for i := 1; i <= 5; i++ {
			phase = i
			if s := backgroundCheck(t, c, &r); s.Intermittent != (i == 5) {
				t.Fatalf("observation %d: intermittent %v", i, s.Intermittent)
			}
		}
		previous := len(e.launches)
		r.Repair = true
		begin(t, c, r)
		if s := finish(t, c); s.Intermittent || s.QuickCheck == confirmed || s.Error != "" || !s.AutoManaged || (len(e.launches) > previous) != confirmed {
			t.Fatalf("confirmed=%v quick=%v launches=%d err=%q", confirmed, s.QuickCheck, len(e.launches)-previous, s.Error)
		}
	}
}

func TestBackgroundCheckKeepsOnlyHealthyReference(t *testing.T) {
	for _, scenario := range []string{"healthy", "manual", "partial", "changed host", "slow", "failure", "expired", "handover"} {
		t.Run(scenario, func(t *testing.T) {
			r := rememberedRequest()
			c, e := setup(t, System{Probe: func(_ context.Context, s []string, n int) probe.Report {
				y := 100
				if n == 1 {
					switch scenario {
					case "partial":
						return selectedSamples(n, y, 110, []string{"youtube"})
					case "changed host":
						sample := paired(n, y, 110)
						sample.Results[0].Host = "i.ytimg.com"
						return sample
					case "slow":
						y = 550
					case "failure":
						y = 0
					}
				}
				return selectedSamples(n, y, 110, s)
			}})
			begin(t, c, r)
			if s := finish(t, c); s.Error != "" || c.recent == nil {
				t.Fatalf("missing tune: %s", s.Error)
			}
			last := c.recent
			at := last.at
			prev := len(e.launches)
			check := Request{Action: "check", Network: r.Network, Selection: r.Selection}
			switch scenario {
			case "manual":
				check.Network = nil
			case "handover":
				check.Network = new(2)
			case "expired":
				last.at = time.Now().Add(-recheckWindow)
			}
			begin(t, c, check)
			if s := finish(t, c); (s.Error != "") != (scenario == "partial") {
				t.Fatalf("unexpected check result: %q", s.Error)
			}
			if scenario != "healthy" {
				if c.recent != nil {
					t.Fatal("stale reference")
				}
				return
			}
			if c.recent != last || c.recent.at != at {
				t.Fatal("healthy observation lost or extended the full tune")
			}
			begin(t, c, r)
			if s := finish(t, c); !s.QuickCheck || s.Error != "" || len(e.launches) != prev || c.recent != last || c.recent.at != at {
				t.Fatalf("quick=%v launches=%d err=%q", s.QuickCheck, len(e.launches)-prev, s.Error)
			}
		})
	}
}
