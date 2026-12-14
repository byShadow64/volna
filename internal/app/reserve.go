package app

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/tune"
)

// A standby belongs to one live session. It can shorten a search, never
// authorize an interruption or replace the confirmation passes. Unlike the
// on-disk hints, every candidate here was measured in this process.
const standbyLifetime = time.Hour

type standby struct {
	at        time.Time
	network   int
	selection string
	dns       catalog.Plan
	checked   time.Time
	failed    map[healthTarget]bool
}

func (c *Controller) clearReserveLocked() {
	c.reserve = nil
	c.state.Reserves = nil
	c.state.ReserveUsed = false
}

func (c *Controller) expireReserveLocked(now time.Time) {
	if b := c.reserve; b != nil && c.state.Busy == "" && (now.Before(b.at) || now.Sub(b.at) >= standbyLifetime) {
		c.clearReserveLocked()
	}
}

func (c *Controller) beginReserveLocked(r Request) {
	c.expireReserveLocked(time.Now())
	if r.Action == "tune" {
		c.state.ReserveUsed = false
	}
	b := c.reserve
	if b == nil {
		return
	}
	if r.Network != nil && b.network != *r.Network {
		c.clearReserveLocked()
		return
	}
	switch r.Action {
	case "check", "dns-test", "dns-port", "dns-ping", "reference":
	case "tune":
		if r.Network == nil || b.selection != r.signature() {
			c.clearReserveLocked()
		}
	default:
		c.clearReserveLocked()
	}
}

func (c *Controller) finishReserveLocked(r Request, success bool, now time.Time) {
	if !c.state.AutoManaged || c.sys.Proxy || c.stopPending {
		c.clearReserveLocked()
		return
	}
	if r.Action == "check" && c.reserve != nil {
		b := c.reserve
		b.checked, b.failed = time.Time{}, nil
		if success && !r.Full && r.Network != nil && len(c.state.Measurements) == 1 {
			b.checked = now
			b.failed = make(map[healthTarget]bool)
			for _, row := range c.state.Measurements[0].Results {
				if row.Attempts == 1 && !row.OK && repairable(row) {
					b.failed[healthTarget{row.Service, row.Host}] = true
				}
			}
		}
		return
	}
	if r.Action != "tune" {
		return
	}
	if !success || r.Network == nil || c.savePending {
		c.clearReserveLocked()
		return
	}
	if b := c.reserve; b != nil {
		b.checked, b.failed = time.Time{}, nil
		if c.state.ReserveUsed {
			// A promoted standby is no longer a spare. Never substitute
			// the route that just failed. Preserve the other routes' age.
			c.state.Reserves = maps.Clone(c.state.Reserves)
			maps.DeleteFunc(c.state.Reserves, func(id, option string) bool {
				return option == activeRoute(c.state.Active, id)
			})
			return
		}
		if c.state.QuickCheck && sameProviders(b.dns, c.state.DNS) {
			return
		}
	}
	c.clearReserveLocked()
	routes := rankStandby(r, c.state)
	if len(routes) > 0 {
		c.reserve = &standby{at: now, network: *r.Network, selection: r.signature(), dns: maps.Clone(c.state.DNS)}
		c.state.Reserves = routes
	}
}

func activeRoute(plan *profiles.Selection, id string) string {
	if plan == nil {
		return Direct
	}
	return plan.Route(id)
}

type standbyScore struct{ tail, sum int }

// The probe already rejected duplicate hosts and malformed counters. Demand
// the exact same endpoints as the control, with a successful reply every
// time. A slower spare can still be useful when the primary fails entirely.
func scoreStandby(report probe.Report, hosts []string, id string, rounds int) standbyScore {
	var score standbyScore
	count := 0
	for _, row := range report.Results {
		if row.Service != id {
			continue
		}
		if !slices.Contains(hosts, row.Host) || !row.OK || row.PolicyInterrupted ||
			row.Attempts != rounds || row.Successes != rounds {
			return standbyScore{}
		}
		count++
		score.tail = max(score.tail, row.TailMs)
		score.sum += row.Ms
	}
	if count != len(hosts) {
		return standbyScore{}
	}
	return score
}

// Rank only screened routes, including direct when a profile is active.
// Prefer the lowest worst response, then the lowest sum of host medians.
// Ties keep screening order. Never advertise a rejected joint trial.
func rankStandby(r Request, s State) map[string]string {
	if len(s.Measurements) < 2 || s.Measurements[0].Profile != Direct {
		return nil
	}
	last := s.Measurements[len(s.Measurements)-1].Profile
	if s.Best == "" && (last == profiles.SmartSystem || last == profiles.SmartBrowser || last == Direct) {
		return nil
	}
	hosts := make(map[string][]string)
	for _, row := range byRoute(s.Measurements[0].Report).Results {
		hosts[row.Service] = append(hosts[row.Service], row.Host)
	}
	var fresh, rejected probe.Report
	for _, m := range s.Measurements {
		switch m.Profile {
		case "verify-direct":
			fresh = byRoute(m.Report)
		case "verify-candidate":
			rejected = byRoute(m.Report)
		}
	}
	allowed := profiles.For(r.Profile)
	best := make(map[string]standbyScore)
	out := make(map[string]string)
	routes := profiles.RouteIDs(r.Services)
	for _, m := range s.Measurements {
		if m.Profile != Direct && !slices.ContainsFunc(allowed, func(o profiles.Option) bool { return o.ID == m.Profile }) {
			continue
		}
		report := byRoute(m.Report)
		for _, id := range routes {
			if activeRoute(s.Active, id) == m.Profile {
				continue
			}
			// A failed combination can disprove an earlier screen.
			if rejected.Total > 0 && m.Profile != Direct && (!steadyService(rejected, id) || !tune.NoRegression(rejected, fresh, []string{id})) {
				continue
			}
			value := scoreStandby(report, hosts[id], id, 3)
			if m.Profile == Direct && fresh.Total > 0 && scoreStandby(fresh, hosts[id], id, 5).tail == 0 {
				continue
			}
			prev, ok := best[id]
			if value.tail > 0 && (!ok || value.tail < prev.tail || value.tail == prev.tail && value.sum < prev.sum) {
				best[id], out[id] = value, m.Profile
			}
		}
	}
	return out
}

func repairable(row probe.Result) bool {
	if row.PolicyInterrupted {
		return false
	}
	switch row.Problem {
	case "", "network", "dns", "timeout", "blocked":
		return true
	}
	return false
}

// Do not infer the affected route from a grouped AI entry. The current
// check has to identify the same failing endpoint as the health check, or
// confirm sustained latency there. A policy reply disqualifies the shortcut.
func (c *Controller) standbyPlan(wanted profiles.Selection, original *profiles.Selection, t *tuneTrial, now time.Time) *profiles.Selection {
	b := c.reserve
	if b == nil || t.current == nil || t.retryDNS || !sameProviders(b.dns, c.state.DNS) ||
		now.Before(b.checked) || now.Sub(b.checked) > slowWindow || now.Sub(b.at) >= standbyLifetime {
		return nil
	}
	plan := profiles.Selection{Profile: profiles.SmartSystem, Services: wanted.Services, Routes: map[string]string{}}
	if profiles.Native(wanted.Profile) {
		plan.Profile = profiles.SmartBrowser
	}
	for _, id := range profiles.RouteIDs(wanted.Services) {
		plan.Routes[id] = activeRoute(original, id)
	}
	confirmed := make(map[string]bool)
	for _, row := range t.current.Results {
		if !slices.Contains(t.repair, row.Service) {
			continue
		}
		if row.Attempts != 3 || !repairable(row) {
			return nil
		}
		k := healthTarget{row.Service, row.Host}
		if row.OK && row.Successes == row.Attempts {
			h := c.latency.rows[k]
			if h.slow < slowConfirmations || !h.degraded(row.Ms) {
				continue
			}
		} else if !b.failed[k] {
			return nil
		}
		id := row.Service
		if id == "ai" {
			id = profiles.AIRoute(row.Host)
		}
		option := c.state.Reserves[id]
		if option == "" || option == activeRoute(original, id) {
			return nil
		}
		plan.Routes[id] = option
		confirmed[row.Service] = true
	}
	if len(confirmed) != len(t.repair) {
		return nil
	}
	return &plan
}

// Keep the first pass scoped to the affected services. The joint trial
// later tests the assembled profile against *all* selected services.
func (c *Controller) tryStandby(ctx context.Context, wanted profiles.Selection, original *profiles.Selection, t *tuneTrial) (bool, string, error) {
	plan := c.standbyPlan(wanted, original, t, time.Now())
	if plan == nil {
		return false, "", nil
	}
	if t.direct == nil {
		baseline, err := c.directBaseline(ctx, wanted.Services)
		if err != nil {
			return false, "", err
		}
		t.direct = &baseline
	}
	before, direct := byRoute(*t.current), byRoute(*t.direct)
	changed := changedRoutes(*plan, original)
	revert := true
	for _, id := range changed {
		revert = revert && plan.Route(id) == Direct
	}
	candidate := direct
	if !revert {
		c.progress("Проверяем сохранённые настройки сети…")
		screen := *plan
		// When one regular profile covers the whole affected group, use
		// the same candidate as the full search, including its scope.
		ids := profiles.RouteIDs(t.repair)
		first := plan.Route(ids[0])
		if !slices.ContainsFunc(ids, func(id string) bool { return plan.Route(id) != first }) {
			screen = trialSelection(first, wanted.Services, t.repair, original)
		}
		if err := plan.Validate(); err != nil {
			return false, "", err
		}
		if err := c.start(ctx, screen); err != nil {
			return false, "", err
		}
		report, err := c.measure(ctx, screen.Profile, t.repair, 3)
		if err != nil {
			return false, "", err
		}
		if err = c.stop(); err != nil {
			return false, "", err
		}
		// The scoped screen is not a result for the full selection.
		c.update(func(s *State) { s.Measurements = nil })
		candidate = byRoute(report)
	}
	if !standbyGain(*plan, changed, candidate, before, direct) {
		return false, "", nil
	}
	c.update(func(s *State) { s.Measurements = []Measurement{{Direct, *t.direct}} })
	committed, msg, err := c.verifyPlan(ctx, *plan, original, t, *t.direct, revert, true)
	if committed {
		c.update(func(s *State) { s.ReserveUsed = true })
	} else if err == nil {
		// Discard the failed shortcut's display rows. Re-use neither the
		// failed candidate nor a potentially stale direct measurement.
		if err = c.stop(); err == nil {
			c.update(func(s *State) { s.Measurements = nil })
			t.direct = nil
		}
	}
	return committed, msg, err
}

func standbyGain(plan profiles.Selection, changed []string, result, old, direct probe.Report) bool {
	for _, id := range changed {
		only := []string{id}
		if !steadyService(result, id) || slices.ContainsFunc(old.Results, func(row probe.Result) bool {
			return row.Service == id && !repairable(row)
		}) || !tune.Confirm(result, old, only) ||
			(plan.Route(id) != Direct && !tune.Confirm(result, direct, only)) {
			return false
		}
	}
	return len(changed) > 0
}

func confirmStandby(plan profiles.Selection, changed []string, trial *tuneTrial, old *probe.Report, joint, base, fresh probe.Report) bool {
	before := byRoute(*trial.current)
	if !standbyGain(plan, changed, joint, before, base) {
		return false
	}
	if old != nil {
		before = byRoute(*old)
	}
	return standbyGain(plan, changed, joint, before, fresh)
}
