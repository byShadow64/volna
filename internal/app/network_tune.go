package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/tune"
)

// A failed joint DNS trial may still have restored a service. Only retry
// automatic changes with a real gain and no loss anywhere in their category.
// Never split a manual request or attribute a custom site's gain to a rule.
func improvedDNS(r Request, changed map[string]bool, baseline, after probe.Report) map[string]bool {
	groups := make(map[string][]string)
	for _, service := range r.Services {
		id := profiles.CategoryID(service)
		groups[id] = append(groups[id], service)
	}
	gains := make(map[string]bool)
	for id := range changed {
		if r.DNS[id] != "auto" {
			return nil
		}
		if tune.Confirm(after, baseline, groups[id]) {
			gains[id] = true
		}
	}
	return gains
}

// DNS alone may restore some or all of the failing routes. Compare the
// very same endpoints on both sides of the DNS change, using the original
// background evidence. A new failure on a sibling host is not a new target.
func (t *tuneTrial) afterDNS(w *latencyWatch, services []string) {
	t.repairRoutes = slices.DeleteFunc(t.repairRoutes, func(route string) bool {
		return !slices.ContainsFunc(t.current.Results, func(row probe.Result) bool {
			if resultRoute(row) != route || !w.recurringFailure(row) {
				return false
			}
			return slices.ContainsFunc(t.initial.Results, func(old probe.Result) bool {
				return old.Service == row.Service && old.Host == row.Host && old.Kind == row.Kind && w.recurringFailure(old)
			})
		})
	})
	t.repair = affectedServices(services, t.repairRoutes)
}

// An explicit DNS selection is a constraint. Only categories previously
// assigned by this session's auto-tune can be reconsidered. Never move a
// browser-only choice into a Windows policy.
func (c *Controller) optimizeNetwork(ctx context.Context, r Request, original *profiles.Selection, trial *tuneTrial) (string, error) {
	before := c.Snapshot()
	choices := remainingDNS(r, before.DNS)
	if r.Repair || r.Full || r.NetworkKey != "" {
		for _, id := range before.AutoDNS {
			if r.DNS[id] == "auto" {
				choices[id] = "auto"
			}
		}
	}
	if len(trial.repair) > 0 {
		for id := range choices {
			if !slices.ContainsFunc(trial.repair, func(service string) bool { return profiles.CategoryID(service) == id }) {
				delete(choices, id)
			}
		}
	}
	runProfiles := func(note string, retryDNS bool) (string, error) {
		trial.retryDNS = retryDNS
		c.update(func(s *State) { s.Tested = r.Services })
		msg, err := c.optimize(ctx, r.Selection, original, trial)
		if err != nil {
			return "", err
		}
		return note + " " + msg, nil
	}
	if r.Scope == "windows" && c.sys.RetryDNSCleanup != nil {
		if err := c.retryDNSCleanup(); err != nil {
			return "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(choices) == 0 || len(before.DNS) > 0 && before.Scope != r.Scope {
		return runProfiles("Сохранены действующие правила DNS.", false)
	}
	if r.Scope == "browser" && c.sys.Proxy {
		return runProfiles("DNS определяет внешний прокси.", false)
	}
	c.progress("DNS · сравниваем ответы системы и провайдеров по категориям…")
	dnsContext := catalog.WithServices(ctx, r.Services)
	if trial.memory != nil {
		dnsContext = catalog.WithPreviousDNS(dnsContext, trial.memory.DNS)
	}
	candidates, err := c.sys.OptimizeDNS(dnsContext, choices)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || candidates.Validate() != nil {
		return runProfiles("Не удалось проверить DNS. Сохранены прежние правила.", true)
	}
	next := make(catalog.Plan)
	maps.Copy(next, before.DNS)
	changed := map[string]bool{}
	for id, candidate := range candidates {
		provider, requested := choices[id]
		if requested && candidate.Matches(provider) &&
			candidate.Total > 0 && candidate.Total == catalog.OptimizeTotal(dnsContext, id) && candidate.Passed == candidate.Total {
			old := next[id]
			next[id] = candidate
			if old.Provider == candidate.Provider && old.Backup == candidate.Backup {
				continue
			}
			changed[id] = true
		}
	}
	if len(changed) == 0 {
		msg, err := runProfiles("DNS без изменений. Устойчивого преимущества нет.", false)
		// The resolver pair can stay put even when a new service adds
		// samples. Refresh only the evidence, without replacing the lease.
		if err == nil && !maps.Equal(next, before.DNS) {
			c.update(func(s *State) { s.DNS = next })
		}
		return msg, err
	}

	// A public DNS answer need not be usable for HTTPS. Compare the same
	// profile on both sides of the DNS change, before testing new profiles.
	var baseline probe.Report
	// A category outside the selected services cannot change their routes.
	check := slices.ContainsFunc(r.Services, func(service string) bool {
		return changed[profiles.CategoryID(service)]
	})
	if check {
		c.progress("DNS · проверяем HTTPS с исходными настройками…")
		if trial.initial != nil {
			baseline = *trial.initial
		} else {
			baseline, err = c.probe(ctx, r.Services, 3)
			if err != nil {
				return "", err
			}
			trial.initial, trial.current = &baseline, &baseline
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c.progress("DNS · проверяем выбранные правила…")
	if len(before.AutoDNS) != 0 {
		// If neither plan can be installed, do not claim that the old
		// auto-managed rules are still active.
		defer c.update(func(s *State) {
			if len(s.DNS) == 0 {
				s.AutoDNS = nil
			}
		})
	}
	restoreDNS := func() error {
		c.mu.Lock()
		closing := c.closed
		c.mu.Unlock()
		if closing || len(before.DNS) == 0 {
			return c.stopDNS()
		}
		if before.Scope == "windows" {
			if err := c.stopDNS(); err != nil {
				return err
			}
		}
		if err := c.applyDNS(before.DNS, before.Scope); err != nil {
			// A browser replacement is atomic. If it failed the rejected
			// candidate is still active, so explicitly remove it.
			return errors.Join(fmt.Errorf("не удалось восстановить исходный DNS: %w", err), c.stopDNS())
		}
		return nil
	}
	installed := before.DNS
	for retry := false; ; retry = true {
		// If only a service outside the changed categories regressed, a
		// second measurement may use the same lease without reconnecting.
		if !sameProviders(installed, next) {
			windowsLease := r.Scope == "windows" && len(installed) > 0
			if windowsLease {
				if err = c.stopDNS(); err != nil {
					if retry {
						err = errors.Join(err, restoreDNS())
					}
					return "", err
				}
			}
			if err = ctx.Err(); err != nil {
				return "", errors.Join(err, restoreDNS())
			}
			if err = c.applyDNS(next, r.Scope); err != nil {
				if r.Scope == "windows" && c.sys.RetryDNSCleanup != nil {
					// Never install a second lease over incomplete cleanup.
					return "", err
				}
				if retry || windowsLease {
					if undo := restoreDNS(); undo != nil {
						return "", errors.Join(err, undo)
					}
				}
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				return runProfiles("DNS без изменений. "+err.Error(), true)
			}
			installed = next
		}
		if !check {
			break
		}
		c.progress("DNS · проверяем HTTPS после смены серверов…")
		var after probe.Report
		if original == nil {
			// With no running profile this is also the first screening
			// pass. Keep the two fresh five-round confirmations separate.
			after, err = c.directBaseline(ctx, r.Services)
		} else {
			after, err = c.probe(ctx, r.Services, 3)
		}
		if err != nil {
			return "", errors.Join(err, restoreDNS())
		}
		safe := tune.NoRegression(after, baseline, r.Services)
		var gains map[string]bool
		if !safe || retry {
			gains = improvedDNS(r, changed, baseline, after)
		}
		if safe && (!retry || len(gains) == len(changed)) {
			trial.current = &after
			if original == nil {
				trial.direct = &after
			}
			break
		}
		if retry || len(gains) == 0 {
			if err = restoreDNS(); err != nil {
				return "", err
			}
			return runProfiles("Проверка HTTPS показала ухудшение. Восстановлен прежний DNS.", true)
		}
		// Try just once, keeping the original reference for every service.
		// The first candidate has been published and must stay immutable.
		next = maps.Clone(installed)
		for id := range changed {
			if gains[id] {
				continue
			}
			if old, ok := before.DNS[id]; ok {
				next[id] = old
			} else {
				delete(next, id)
			}
		}
		changed = gains
	}
	if ctx.Err() != nil {
		return "", errors.Join(ctx.Err(), restoreDNS())
	}
	c.update(func(s *State) { s.Tested = r.Services })
	if r.Repair {
		trial.afterDNS(&c.latency, r.Services)
	}
	var msg string
	if r.Repair && len(trial.repairRoutes) == 0 {
		// The post-DNS control covers every selected service. Commit it without
		// stopping a working engine. keepConnection checks cancellation and exit.
		profile := Direct
		if original != nil {
			profile = original.Profile
		}
		_, err = c.keepConnection(ctx, nil, profile, *trial.current, false)
		trial.proven = trial.current
		msg = "Профиль без изменений."
	} else {
		msg, err = c.optimize(ctx, r.Selection, original, trial)
	}
	// optimize commits an improved profile under the same mutex. A DNS-only
	// improvement needs its own commit point so cancellation cannot keep it.
	c.mu.Lock()
	if err == nil && c.state.Busy != "committing" {
		if err = ctx.Err(); err == nil {
			c.state.Busy = "committing"
			msg = "Профиль без изменений."
		}
	}
	if err == nil {
		managed := slices.Clone(before.AutoDNS)
		for id := range changed {
			if choices[id] == "auto" && !slices.Contains(managed, id) {
				managed = append(managed, id)
			}
		}
		slices.Sort(managed)
		c.state.AutoDNS = managed
	}
	c.mu.Unlock()
	if err != nil {
		return "", errors.Join(err, restoreDNS())
	}
	return fmt.Sprintf("DNS обновлён для %d из %d категорий. %s", len(changed), len(choices), msg), nil
}
