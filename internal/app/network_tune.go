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
	managed := slices.Clone(before.AutoDNS)
	for id, candidate := range candidates {
		provider, requested := choices[id]
		if requested && (provider == "auto" || provider == candidate.Provider) &&
			candidate.Total > 0 && candidate.Total == catalog.OptimizeTotal(dnsContext, id) && candidate.Passed == candidate.Total {
			old := next[id]
			next[id] = candidate
			if old.Provider == candidate.Provider && old.Backup == candidate.Backup {
				continue
			}
			changed[id] = true
			if provider == "auto" && !slices.Contains(managed, id) {
				managed = append(managed, id)
			}
		}
	}
	added := len(changed)
	if added == 0 {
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
	// Use a single pair of concurrent HTTPS checks even for all three.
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
			return fmt.Errorf("не удалось восстановить исходный DNS: %w", err)
		}
		return nil
	}
	// Browser replacements are atomic. Windows must release the old lease.
	if r.Scope == "windows" && len(before.DNS) > 0 {
		if err = c.stopDNS(); err != nil {
			return "", err
		}
		// Releasing Windows DNS can block in the policy service. If the
		// user cancelled in the meantime, restore only the original lease.
		if err = ctx.Err(); err != nil {
			return "", errors.Join(err, restoreDNS())
		}
	}
	if err = c.applyDNS(next, r.Scope); err != nil {
		if r.Scope == "windows" && c.sys.RetryDNSCleanup != nil {
			// Neither cancellation nor a profile-only fallback can resolve
			// a partially applied Windows policy. Report the full failure.
			return "", err
		}
		if r.Scope == "windows" && len(before.DNS) > 0 {
			if undo := restoreDNS(); undo != nil {
				return "", errors.Join(err, undo)
			}
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return runProfiles("DNS без изменений. "+err.Error(), true)
	}
	if check {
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
		if !tune.NoRegression(after, baseline, r.Services) {
			if err = restoreDNS(); err != nil {
				return "", err
			}
			return runProfiles("Проверка HTTPS показала ухудшение. Восстановлен прежний DNS.", true)
		}
		trial.current = &after
		if original == nil {
			trial.direct = &after
		}
	}
	if ctx.Err() != nil {
		return "", errors.Join(ctx.Err(), restoreDNS())
	}
	c.update(func(s *State) { s.Tested = r.Services })
	msg, err := c.optimize(ctx, r.Selection, original, trial)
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
		slices.Sort(managed)
		c.state.AutoDNS = managed
	}
	c.mu.Unlock()
	if err != nil {
		return "", errors.Join(err, restoreDNS())
	}
	return fmt.Sprintf("DNS обновлён для %d из %d категорий. %s", added, len(choices), msg), nil
}
