package app

import (
	"slices"
	"time"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/tune"
)

// Impact compares two measured connections. A quick check is never a new
// improvement. No counters here are inferred from a trial that was rolled back.
type Impact struct {
	Total         int  `json:"total"`
	Before        int  `json:"before"`
	After         int  `json:"after"`
	Restored      int  `json:"restored"`
	Lost          int  `json:"lost"`
	Matched       int  `json:"matched"`
	BeforeMs      int  `json:"beforeMs"`
	AfterMs       int  `json:"afterMs"`
	ElapsedMs     int  `json:"elapsedMs"`
	DNSChanged    bool `json:"dnsChanged"`
	RoutesChanged bool `json:"routesChanged"`
	Repair        bool `json:"repair"`
}

type endpointID struct{ service, host, kind string }

func measureImpact(before, after probe.Report, services []string) *Impact {
	valid := func(r probe.Report) bool {
		return len(r.Results) > 0 && r.Results[0].Attempts >= 3 && tune.Complete(r, services, r.Results[0].Attempts)
	}
	if before.Total != after.Total || !valid(before) || !valid(after) {
		return nil
	}
	original := make(map[endpointID]probe.Result, before.Total)
	for _, row := range before.Results {
		original[endpointID{row.Service, row.Host, row.Kind}] = row
	}
	change := &Impact{Total: before.Total, Before: before.Passed, After: after.Passed}
	var oldTimes, newTimes []int
	for _, item := range after.Results {
		old, paired := original[endpointID{item.Service, item.Host, item.Kind}]
		if !paired {
			return nil
		}
		switch {
		case !old.OK && item.OK:
			change.Restored++
		case old.OK && !item.OK:
			change.Lost++
		case old.OK && item.OK && !item.PolicyInterrupted && !old.PolicyInterrupted:
			oldTimes = append(oldTimes, old.Ms)
			newTimes = append(newTimes, item.Ms)
		}
	}
	if n := len(oldTimes); n > 0 {
		// Match the median convention used by the probe dashboard.
		slices.Sort(oldTimes)
		slices.Sort(newTimes)
		change.Matched = n
		change.BeforeMs = (oldTimes[(n-1)/2] + oldTimes[n/2]) / 2
		change.AfterMs = (newTimes[(n-1)/2] + newTimes[n/2]) / 2
	}
	return change
}

// The first direct result may already include new DNS. Prefer the actual
// pre-DNS control, or the user's existing connection, whenever available.
func (c *Controller) publishImpact(r Request, original *profiles.Selection, trial *tuneTrial, dnsChanged bool, start time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	routesChanged := c.state.Plan != nil && len(changedRoutes(*c.state.Plan, original)) > 0 ||
		original != nil && c.state.Active == nil && c.state.Best == Direct
	if !dnsChanged && !routesChanged {
		return
	}
	initial := trial.initial
	if initial == nil && original == nil && !dnsChanged {
		for _, m := range c.state.Measurements {
			if m.Profile == Direct {
				initial = &m.Report
				break
			}
		}
	}
	if initial == nil && original == nil && trial.direct != nil && !dnsChanged {
		initial = trial.direct
	}
	final := trial.proven
	if final == nil && dnsChanged && c.state.Plan == nil && c.state.Best == "" {
		// An unsuccessful profile trial may still leave a confirmed DNS-only
		// change with the original profile. Use its post-DNS control.
		final = trial.current
	}
	if initial == nil || final == nil || initial == final {
		return
	}
	impact := measureImpact(*initial, *final, r.Services)
	if impact == nil {
		return
	}
	impact.DNSChanged, impact.RoutesChanged, impact.Repair = dnsChanged, routesChanged, r.Repair
	impact.ElapsedMs = max(1, int(time.Since(start).Milliseconds()))
	c.state.Impact = impact
}
