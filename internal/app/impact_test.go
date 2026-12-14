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

func TestMatchedImpact(t *testing.T) {
	ids := []string{"youtube", "discord"}
	first, final := paired(3, 110, 0), paired(5, 90, 900)
	slices.Reverse(final.Results)
	if got := measureImpact(first, final, ids); got == nil || *got != (Impact{Total: 2, Before: 1, After: 2, Restored: 1, Matched: 1, BeforeMs: 110, AfterMs: 90}) {
		t.Fatal(got)
	}
	// Losing the slow host must not turn a real regression into an apparent gain.
	got := measureImpact(final, first, ids)
	if got.Lost != 1 || got.BeforeMs != 90 || got.AfterMs != 110 {
		t.Fatal(got)
	}
	if got := measureImpact(paired(3, 110, 75), final, ids); got.Matched != 2 || got.BeforeMs != 92 || got.AfterMs != 495 {
		t.Fatal(got)
	}
	first.Results[0].PolicyInterrupted = true
	if got := measureImpact(first, final, ids); got.Matched != 0 || got.BeforeMs != 0 || got.AfterMs != 0 {
		t.Fatal(got)
	}
	for _, change := range []func(*probe.Report){
		func(r *probe.Report) { r.Results[0].Host = "new.host" },
		func(r *probe.Report) { r.Results[0].Kind = "tls" },
		func(r *probe.Report) { r.Results = nil },
		func(r *probe.Report) { r.Passed++ },
		func(r *probe.Report) { r.Total++ },
		func(r *probe.Report) { r.Results[0].Attempts = 1 },
	} {
		r := paired(5, 90, 900)
		change(&r)
		if got := measureImpact(first, r, ids); got != nil {
			t.Fatal(got)
		}
	}
}

func TestImpactSourceAndLifetime(t *testing.T) {
	for _, dns := range []bool{false, true} {
		r := networkRequest("browser", "chat", "video")
		r.Network = new(int)
		if !dns {
			r.Scope = ""
			r.DNS = nil
		}
		var e *engine
		applied := false
		c, e := setup(t, System{
			OptimizeDNS: networkPlan,
			EnableDNS: func(catalog.Plan, string) (func() error, error) {
				applied = true
				return func() error { applied = false; return nil }, nil
			},
			Probe: func(_ context.Context, _ []string, n int) probe.Report {
				if p := current(e); p == r.Profile || p == profiles.SmartBrowser {
					return paired(n, 93, 70)
				}
				if applied {
					return paired(n, 290, 240)
				}
				return paired(n, 430, 0)
			},
		})
		begin(t, c, r)
		res := finish(t, c)
		delta := res.Impact
		if res.Error != "" || delta == nil || delta.Total != 2 || delta.Restored != 1 || delta.BeforeMs != 430 || delta.AfterMs != 93 ||
			delta.DNSChanged != dns || !delta.RoutesChanged || delta.ElapsedMs <= 0 {
			t.Fatalf("DNS=%v impact=%+v state=%+v", dns, delta, res)
		}
		delta.Before = 12
		if c.Snapshot().Impact.Before != 1 {
			t.Fatal("impact escaped by reference")
		}
		begin(t, c, r)
		res = finish(t, c)
		if !res.QuickCheck || res.Impact != nil {
			t.Fatalf("quick probe credited another speed gain: %+v", res)
		}
	}
}

func TestImpactRequiresConfirmedTransition(t *testing.T) {
	r := networkRequest("browser", "chat", "video")
	before, final := paired(3, 210, 220), paired(3, 140, 130)
	start := time.Now()
	c := New(System{Ready: func() bool { return true }})
	trial := &tuneTrial{initial: &before, current: &final}
	c.publishImpact(r, nil, trial, false, start)
	if c.Snapshot().Impact != nil {
		t.Fatal("unchanged run")
	}
	c.publishImpact(r, nil, trial, true, start)
	if x := c.Snapshot().Impact; x == nil || !x.DNSChanged || x.RoutesChanged || x.BeforeMs != 215 {
		t.Fatal(x)
	}
	c.state = State{Plan: &profiles.Selection{Profile: "local", Services: r.Services}}
	c.publishImpact(r, nil, trial, true, start)
	if c.Snapshot().Impact != nil {
		t.Fatal("unconfirmed promotion")
	}
	trial = &tuneTrial{direct: &before, proven: &final}
	c.publishImpact(r, nil, trial, false, start)
	if x := c.Snapshot().Impact; x == nil || !x.RoutesChanged {
		t.Fatal(x)
	}
	c.state.Impact = nil
	final.Results[0].Host = "mismatch"
	c.publishImpact(r, nil, trial, false, start)
	if c.Snapshot().Impact != nil {
		t.Fatal("mixed endpoints")
	}
}

func TestCandidateMustKeepScreenedHomepage(t *testing.T) {
	withThumbnail := func(rounds, page, image int) probe.Report {
		r := paired(rounds, page, 110)
		row := probe.Result{Service: "youtube", Host: "i.ytimg.com", Attempts: rounds}
		if image > 0 {
			row.Ms, row.TailMs, row.Successes, row.OK = image, image, rounds, true
			r.Passed++
		}
		r.Total++
		r.Results = append(r.Results, row)
		return r
	}
	base, fresh := withThumbnail(3, 0, 0), withThumbnail(5, 0, 0)
	trial := &tuneTrial{entries: []string{"youtube"}}
	if trial.routeGain(withThumbnail(5, 0, 75), base, fresh, "youtube") ||
		!trial.routeGain(withThumbnail(5, 220, 75), base, fresh, "youtube") {
		t.Fatal("a thumbnail replaced homepage recovery")
	}
}
