package app

import (
	"context"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/probe"
)

func TestRiskEarlyWarningIsNotRepairEvidence(t *testing.T) {
	// A five-minute polling interval can reveal a steady rise earlier
	// than the three distinct, strongly degraded checks needed for repair.
	n, now := 7, time.Unix(100, 0)
	var w latencyWatch
	for i, ms := range []int{100, 130, 165} {
		now = now.Add(5 * time.Minute)
		if w.observe(n, paired(1, ms, 100), now) != 0 || (i < 2 && w.risk != nil) {
			t.Fatalf("premature signal at %d: %+v", ms, w.risk)
		}
	}
	want := ConnectionRisk{Kind: "latency", Service: "youtube", Host: "www.youtube.com", BaselineMs: 100, RecentMs: 165, Samples: 3}
	if w.risk == nil || *w.risk != want || len(w.confirmed(&n, paired(3, 900, 100), now)) > 0 {
		t.Fatalf("warning lost or promoted to repair: %+v", w.risk)
	}
	w.observe(n, paired(1, 120, 100), now.Add(30*time.Second))
	if w.risk != nil {
		t.Fatalf("did not clear on recovery: %+v", w.risk)
	}
}

func TestRiskRejectsNoise(t *testing.T) {
	for _, tt := range []struct {
		ms   []int
		want bool
	}{
		{[]int{100, 100, 101, 100, 100, 100, 2000}, false},
		{[]int{50, 80, 109}, false},   // total <60 ms
		{[]int{125, 150, 187}, false}, // total <50%
		{[]int{70, 89, 180}, false},   // step <20 ms
		{[]int{126, 151, 190}, false}, // step <20%
		{[]int{126, 165, 190}, false},
		{[]int{100, 1000, 130}, false},
		{[]int{100, 120, 160}, true},
		{[]int{125, 150, 188}, true},
	} {
		var w latencyWatch
		for i, ms := range tt.ms {
			w.observe(1, paired(1, ms, 100), time.Unix(int64(i), 0))
		}
		if (w.risk != nil) != tt.want {
			t.Errorf("%v: risk %+v, want warning %t", tt.ms, w.risk, tt.want)
		}
	}
}

func TestRiskIntermittentFailureWindow(t *testing.T) {
	n, now := 42, time.Unix(100, 0)
	var w latencyWatch
	for i, step := range []struct {
		problem string
		misses  int
	}{
		{"", 0}, {"", 0}, {"", 0}, {"", 0}, {"", 0},
		{"dns", 0}, {"", 0}, {"timeout", 2}, {"", 2}, {"network", 3},
		{"", 2}, {"", 0}, {"", 0}, {"", 0}, {"timeout", 0},
	} {
		sample := paired(1, 100, 100)
		if step.problem != "" {
			sample = paired(1, 0, 100)
			sample.Results[0].Problem = step.problem
		}
		now = now.Add(time.Minute)
		if w.observe(n, sample, now) != 0 || len(w.confirmed(&n, paired(3, 800, 100), now)) > 0 {
			t.Fatal("intermittent failure counted as a slowdown")
		}
		if step.misses == 0 {
			if w.risk != nil {
				t.Fatalf("false alarm at %d: %+v", i, w.risk)
			}
			continue
		}
		want := ConnectionRisk{Kind: "misses", Service: "youtube", Host: "www.youtube.com", Samples: 5, Misses: step.misses}
		if w.risk == nil || *w.risk != want {
			t.Fatalf("step %d: got %+v, want %+v", i, w.risk, want)
		}
	}
}

func TestRiskEndpointsAreIndependent(t *testing.T) {
	n, now := 7, time.Unix(100, 0)
	var w latencyWatch
	for i := range 3 {
		w.observe(n, paired(1, 100+i*30, 100+i*45), now)
	}
	if w.risk == nil || w.risk.Host != "discord.com" {
		t.Fatalf("missed strongest growth: %+v", w.risk)
	}
	for i := range 3 {
		r := paired(1, 220+i*60, 0)
		r.Results[1].Problem = "timeout"
		if i == 1 {
			r = paired(1, 280, 100)
		}
		w.observe(n, r, now)
	}
	if w.risk == nil || w.risk.Service != "discord" || w.risk.Misses != 2 {
		t.Fatalf("failed to prioritize repeated errors: %+v", w.risk)
	}
	w.observe(n, probe.Report{}, now)
	if w.risk != nil || len(w.trends) != 0 {
		t.Fatal("removed endpoints retained")
	}
}

func TestRiskDoesNotCrossDiscontinuities(t *testing.T) {
	n, now := 7, time.Unix(100, 0)
	for _, edit := range []string{"network change", "time reversal", "sleep", "new host", "challenge", "tls", "portal", "region", "login", "blocked", "cancelled", "mixed policy", "partial"} {
		t.Run(edit, func(t *testing.T) {
			var w latencyWatch
			w.observe(n, paired(1, 100, 100), now)
			w.observe(n, paired(1, 140, 100), now)
			net, at, report := n, now, paired(1, 190, 100)
			switch edit {
			case "network change":
				net++
			case "time reversal":
				at = at.Add(-time.Millisecond)
			case "sleep":
				at = at.Add(8*time.Minute + time.Millisecond)
			case "new host":
				report.Results[0].Host = "i.ytimg.com"
			case "mixed policy":
				report.Results[0].PolicyInterrupted = true
			case "partial":
				report.Results[0].Attempts = 3
			default:
				report.Results = append(report.Results, probe.Result{Service: "youtube", Host: "i.ytimg.com", Attempts: 1, Problem: edit})
			}
			w.observe(net, report, at)
			if w.risk != nil {
				t.Fatalf("false warning: %+v", w.risk)
			}
			w.observe(net, paired(1, 220, 100), at)
			if w.risk != nil {
				t.Fatalf("reused invalid history: %+v", w.risk)
			}
		})
	}
}

func TestRiskResetAfterInterruption(t *testing.T) {
	now := time.Unix(100, 0)
	check := Request{Action: "check", Network: new(int)}
	for _, interrupt := range []string{"cancelled", "manual profile", "detailed", "missing report", "stop"} {
		t.Run(interrupt, func(t *testing.T) {
			var c Controller
			c.state.AutoManaged = true
			for _, ms := range []int{100, 140, 180} {
				c.state.Measurements = []Measurement{{Report: paired(1, ms, 100)}}
				c.updateLatencyLocked(check, true, now)
			}
			if c.state.Risk == nil {
				t.Fatal("expected a warning before interruption")
			}
			r := check
			switch interrupt {
			case "manual profile":
				c.state.AutoManaged = false
			case "detailed":
				r.Full = true
			case "missing report":
				c.state.Measurements = nil
			case "stop":
				r.Action = "stop"
			}
			c.updateLatencyLocked(r, interrupt != "cancelled", now)
			if c.state.Risk != nil || c.latency.risk != nil || len(c.latency.trends) != 0 {
				t.Fatalf("stale warning or evidence after %s", interrupt)
			}
		})
	}
}

func TestRiskOnlyAutomaticUninterruptedChecks(t *testing.T) {
	ms := 100
	c, e := setup(t, System{Probe: func(_ context.Context, _ []string, n int) probe.Report {
		return paired(n, ms, 100)
	}})
	r := rememberedRequest()
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || !s.AutoManaged || s.Risk != nil {
		t.Fatalf("unexpected tune: %+v", s)
	}
	launches := len(e.launches)
	check := Request{Action: "check", Selection: r.Selection, Network: r.Network}
	for i, m := range []int{130, 170} {
		ms = m
		begin(t, c, check)
		s := finish(t, c)
		if s.Error != "" || s.SlowChecks != 0 || len(e.launches) != launches || (s.Risk != nil) != (i == 1) {
			t.Fatalf("check %d: %+v", m, s)
		}
	}
	s := c.Snapshot()
	s.Risk.Kind = "mutated"
	if c.Snapshot().Risk.Kind != "latency" {
		t.Fatal("risk mutation affected controller")
	}
	check.Network = nil
	begin(t, c, check)
	if s := finish(t, c); s.Risk != nil || s.Error != "" {
		t.Fatalf("manual request retained a warning: %+v", s)
	}
}
