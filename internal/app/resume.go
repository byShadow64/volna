package app

import (
	"context"
	"slices"

	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/tune"
)

// Resume only previously successful plans for the exact selection. Always
// measure direct access first. A cached profile, even a valid one, is just
// a candidate and must pass fresh confirmations before being committed.
func (c *Controller) resume(ctx context.Context, wanted profiles.Selection, trial *tuneTrial) (bool, string, error) {
	rec := trial.memory
	if rec == nil || !sameProviders(rec.DNS, c.state.DNS) || trial.retryDNS {
		return false, "", nil
	}
	services := wanted.Services
	plan := rec.plan(Request{Selection: wanted})
	if len(rec.Routes) > 0 && plan == nil {
		return false, "", nil
	}
	c.progress("Проверяем сохранённые настройки сети…")
	if trial.direct == nil {
		baseline, err := c.directBaseline(ctx, services)
		if err != nil {
			return false, "", err
		}
		trial.direct = &baseline
	}
	baseline := *trial.direct
	if plan == nil {
		if !rec.healthy(baseline, services) || !trial.preservesConnection(baseline, services) {
			return false, "", nil
		}
		if _, err := c.record(Direct, baseline); err != nil {
			return false, "", err
		}
		c.update(func(s *State) { s.MemoryHit = true })
		trial.proven = &baseline
		return true, "Все адреса ответили без потерь. Профиль и DNS оставлены без изменений.", nil
	}
	fresh, err := c.probe(ctx, services, 5)
	if err != nil {
		return false, "", err
	}
	if err = c.start(ctx, *plan); err != nil {
		return false, "", err
	}
	joint, err := c.probe(ctx, services, 5)
	if err != nil {
		return false, "", err
	}
	targets, changed := profiles.RouteIDs(services), changedRoutes(*plan, nil)
	result := byRoute(joint)
	if !rec.healthy(joint, services) || !trial.preservesConnection(joint, services) ||
		!tune.ConfirmChanged(result, byRoute(baseline), targets, changed) || !tune.ConfirmChanged(result, byRoute(fresh), targets, changed) {
		return false, "", c.stop()
	}
	for _, m := range []Measurement{{Direct, baseline}, {"verify-direct", fresh}, {plan.Profile, joint}} {
		if _, err := c.record(m.Profile, m.Report); err != nil {
			return false, "", err
		}
	}
	msg, err := c.commitPlan(ctx, *plan, joint, trial, true)
	return err == nil, msg, err
}

func (rec *networkRecord) prefer(options []profiles.Option) []profiles.Option {
	if rec == nil || len(rec.Fallback) == 0 {
		return options
	}
	// No file-supplied profile is ever passed to the launcher. Only change
	// the tie-break order inside this mode's already validated options.
	out := slices.Clone(options)
	slices.SortStableFunc(out, func(a, b profiles.Option) int {
		score := func(id string) int {
			i := slices.Index(rec.Fallback, id)
			if i < 0 {
				return len(rec.Fallback)
			}
			return i
		}
		return score(a.ID) - score(b.ID)
	})
	return out
}

// Keep unaffected routes in the running process during repair trials;
// only the failing groups supply candidate measurements. The final
// confirmation still includes every originally requested service.
func (t *tuneTrial) trialSelection(profile string, services []string, original *profiles.Selection) profiles.Selection {
	candidate := profiles.Selection{Profile: profile, Services: services}
	if len(t.repair) == 0 {
		return candidate
	}
	routes := profiles.RouteIDs(services)
	if len(t.repairRoutes) == len(routes) {
		return candidate
	}
	// A regular preset would change every route in the aggregate AI service.
	// Use explicit overrides even when the previous connection was direct.
	if (original == nil || !original.Generated()) && len(t.repairRoutes) == len(profiles.RouteIDs(t.repair)) {
		candidate.Services = t.repair
		return candidate
	}
	candidate.Profile = profiles.SmartSystem
	if profiles.Native(profile) {
		candidate.Profile = profiles.SmartBrowser
	}
	candidate.Routes = make(map[string]string)
	for _, id := range routes {
		candidate.Routes[id] = activeRoute(original, id)
		if slices.Contains(t.repairRoutes, id) {
			candidate.Routes[id] = profile
		}
	}
	return candidate
}
