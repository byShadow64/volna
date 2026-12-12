package app

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/tune"
)

// An active DNS selection is a constraint. Only fill unconfigured categories
// in the same scope. Never move a browser-only choice into a Windows policy.
func (c *Controller) optimizeNetwork(ctx context.Context, r Request, original *profiles.Selection) (string, error) {
	before := c.Snapshot()
	choices := maps.Clone(r.DNS)
	for id := range before.DNS {
		delete(choices, id)
	}
	runProfiles := func(note string) (string, error) {
		c.update(func(s *State) { s.Tested = r.Services })
		msg, err := c.optimize(ctx, r.Selection, original)
		if err != nil {
			return "", err
		}
		return note + " " + msg, nil
	}
	if len(choices) == 0 || len(before.DNS) > 0 && before.Scope != r.Scope {
		return runProfiles("Сохранены действующие правила DNS.")
	}
	if r.Scope == "browser" && c.sys.Proxy {
		return runProfiles("DNS определяет внешний прокси.")
	}
	if r.Scope == "windows" && c.sys.RetryDNSCleanup != nil {
		if err := c.retryDNSCleanup(); err != nil {
			return "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c.progress("DNS · сравниваем ответы системы и провайдеров по категориям…")
	candidates, err := c.sys.OptimizeDNS(ctx, choices)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || candidates.Validate() != nil {
		return runProfiles("Не удалось проверить DNS. Сохранены прежние правила.")
	}
	next := make(catalog.Plan)
	maps.Copy(next, before.DNS)
	for id, candidate := range candidates {
		provider, requested := choices[id]
		if requested && (provider == "auto" || provider == candidate.Provider) &&
			candidate.Total >= 2 && candidate.Passed == candidate.Total {
			next[id] = candidate
		}
	}
	added := len(next) - len(before.DNS)
	if added == 0 {
		return runProfiles("DNS без изменений. Устойчивого преимущества нет.")
	}

	// A public DNS answer need not be usable for HTTPS. Compare the same
	// profile on both sides of the DNS change, before testing new profiles.
	var baseline probe.Report
	check := len(next["video"].Provider) > 0 && before.DNS["video"].Provider == "" ||
		len(next["chat"].Provider) > 0 && before.DNS["chat"].Provider == ""
	if check {
		c.progress("DNS · проверяем HTTPS с исходными настройками…")
		baseline, err = c.probe(ctx, r.Services, 3)
		if err != nil {
			return "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c.progress("DNS · проверяем выбранные правила…")
	// Browser replacements are atomic. Windows must release the old lease.
	if r.Scope == "windows" && len(before.DNS) > 0 {
		if err = c.stopDNS(); err != nil {
			return "", err
		}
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
			return fmt.Errorf("не удалось восстановить исходный DNS: %w", err)
		}
		return nil
	}
	if err = c.applyDNS(next, r.Scope); err != nil {
		if r.Scope == "windows" && len(before.DNS) > 0 {
			if undo := restoreDNS(); undo != nil {
				return "", errors.Join(err, undo)
			}
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return runProfiles("DNS без изменений. " + err.Error())
	}
	if check {
		c.progress("DNS · проверяем HTTPS после смены серверов…")
		after, problem := c.probe(ctx, r.Services, 3)
		if problem != nil {
			return "", errors.Join(problem, restoreDNS())
		}
		if !tune.NoRegression(after, baseline, r.Services) {
			if err = restoreDNS(); err != nil {
				return "", err
			}
			return runProfiles("Проверка HTTPS показала ухудшение. Восстановлен прежний DNS.")
		}
	}
	if ctx.Err() != nil {
		return "", errors.Join(ctx.Err(), restoreDNS())
	}
	c.update(func(s *State) { s.Tested = r.Services })
	msg, err := c.optimize(ctx, r.Selection, original)
	// optimize commits an improved profile under the same mutex. A DNS-only
	// improvement needs its own commit point so cancellation cannot keep it.
	c.mu.Lock()
	if err == nil && c.state.Busy != "committing" {
		if err = ctx.Err(); err == nil {
			c.state.Busy = "committing"
			msg = "Профиль без изменений."
		}
	}
	c.mu.Unlock()
	if err != nil {
		return "", errors.Join(err, restoreDNS())
	}
	return fmt.Sprintf("DNS обновлён для %d из %d категорий. %s", added, len(choices), msg), nil
}
