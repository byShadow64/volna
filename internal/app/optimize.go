package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/tune"
)

func (c *Controller) candidates(profile string) []profiles.Option {
	if profiles.Native(profile) && c.sys.Proxy {
		return profiles.BrowserOptions[:1]
	}
	return profiles.For(profile)
}

// A direct baseline requires a conflict check before sending any probes.
func (c *Controller) directBaseline(ctx context.Context, services []string) (probe.Report, error) {
	if c.sys.Preflight != nil {
		if err := c.sys.Preflight(); err != nil {
			return probe.Report{}, err
		}
	}
	return c.probe(ctx, services, 3)
}

// Each pass tests every requested service concurrently, with one active
// engine at a time. Return without leaving a candidate enabled on success.
func (c *Controller) screen(ctx context.Context, services []string, options []profiles.Option, direct *probe.Report, affected []string, original *profiles.Selection) (probe.Report, []probe.Report, error) {
	total := len(options) + 1
	c.progress(fmt.Sprintf("1 из %d · Без профиля", total))
	if direct == nil {
		report, err := c.directBaseline(ctx, services)
		if err != nil {
			return probe.Report{}, nil, err
		}
		direct = &report
	}
	baseline, err := c.record(Direct, *direct)
	if err != nil {
		return baseline, nil, err
	}
	targets := services
	if len(affected) > 0 {
		targets = affected
	}
	reports := make([]probe.Report, len(options))
	for i, opt := range options {
		if ctx.Err() != nil {
			return baseline, nil, ctx.Err()
		}
		c.progress(fmt.Sprintf("%d из %d · %s", i+2, total, opt.Name))
		sel := trialSelection(opt.ID, services, affected, original)
		if err := c.start(ctx, sel); err != nil {
			return baseline, nil, fmt.Errorf("%s: %w", opt.Name, err)
		}
		reports[i], err = c.measure(ctx, opt.ID, targets, 3)
		if err != nil {
			return baseline, nil, err
		}
		if err = c.stop(); err != nil {
			return baseline, nil, err
		}
	}
	return baseline, reports, nil
}

// Optimize first discovers a route per service. The fresh confirmation pass
// tests the combined plan, not an extrapolation from separate winners.
func (c *Controller) optimize(ctx context.Context, wanted profiles.Selection, original *profiles.Selection, trial *tuneTrial) (msg string, err error) {
	services := wanted.Services
	// Resolve DNS operations (including any pending rollback) before starting
	// a fresh profile probe. A related DNS trial already measured this path.
	if original != nil && trial.initial == nil {
		c.progress("Проверяем текущее подключение · 3 попытки")
		sample, err := c.probe(ctx, services, 3)
		if err != nil {
			return "", err
		}
		trial.initial, trial.current = &sample, &sample
	}
	if err = c.stop(); err != nil {
		return "", err
	}
	committed := false
	defer func() {
		if !committed {
			if problem := c.restore(original); problem != nil {
				err = errors.Join(err, problem)
			}
		}
	}()
	if original == nil && trial.memory != nil {
		committed, msg, err = c.resume(ctx, wanted, trial)
		if committed || err != nil {
			return msg, err
		}
	}
	opts := trial.memory.prefer(c.candidates(wanted.Profile))
	baseline, reports, err := c.screen(ctx, services, opts, trial.direct, trial.repair, original)
	if err != nil {
		return "", err
	}
	plan := profiles.Selection{Profile: profiles.SmartSystem, Services: services, Routes: map[string]string{}}
	if profiles.Native(wanted.Profile) {
		plan.Profile = profiles.SmartBrowser
	}
	routes := profiles.RouteIDs(services)
	baseRoutes := byRoute(baseline)
	for i, report := range reports {
		reports[i] = byRoute(report)
	}
	useful := false
	affected := profiles.RouteIDs(trial.repair)
	for _, id := range routes {
		route := Direct
		if len(affected) > 0 && !slices.Contains(affected, id) && original != nil {
			route = original.Route(id)
		} else if win := tune.Choose(baseRoutes, reports, id); win >= 0 {
			route = opts[win].ID
			useful = true
		}
		if slices.Contains(services, id) || route != plan.Routes["ai"] {
			plan.Routes[id] = route
		}
	}
	// A broken automatic route can recover by going direct. The direct
	// path still needs to beat two independent samples of the old profile.
	revert := !useful && len(affected) > 0 && original != nil && trial.current != nil &&
		tune.ConfirmChanged(baseRoutes, byRoute(*trial.current), affected, changedRoutes(plan, original))
	if !useful && !revert {
		if original == nil {
			trial.proven = &baseline
		} else {
			trial.proven = trial.current
		}
		if baseline.Passed == 0 {
			return "Не удалось подтвердить доступ к сайтам. Настройки сохранены без изменений.", nil
		}
		return "Профили не дали устойчивого выигрыша. Оставили прежние настройки.", nil
	}
	allDirect := revert && len(changedRoutes(plan, nil)) == 0
	if !allDirect {
		if err = plan.Validate(); err != nil {
			return "", err
		}
	}
	// Recheck direct access and any active profile covering a requested
	// service. Adding a service must not remove protection for existing ones.
	c.progress("Повторная проверка без профиля · 5 попыток")
	fresh, err := c.measure(ctx, "verify-direct", services, 5)
	if err != nil {
		return "", err
	}
	var old *probe.Report
	if original != nil && slices.ContainsFunc(services, original.Routed) {
		c.progress("Проверяем исходный профиль · 5 попыток")
		if err = c.start(ctx, *original); err != nil {
			return "", err
		}
		report, problem := c.measure(ctx, "verify-previous", services, 5)
		if problem != nil {
			return "", problem
		}
		old = &report
		// If the winner is already running, another stop, five probes and
		// a rollback cannot prove a gain on a changed route. Keep it alive.
		if sameServices(original.Services, services) && len(changedRoutes(plan, original)) == 0 {
			if trial.preservesConnection(report, services) &&
				tune.NoRegression(report, baseline, services) && tune.NoRegression(report, fresh, services) {
				trial.proven = &report
			}
			committed = true
			return "Профили не дали устойчивого выигрыша. Оставили прежние настройки.", nil
		}
		if err = c.stop(); err != nil {
			return "", err
		}
	}
	c.progress("Проверяем общую стратегию · 5 попыток")
	profile := Direct
	if !allDirect {
		if err = c.start(ctx, plan); err != nil {
			return "", err
		}
		profile = plan.Profile
	}
	joint, err := c.measure(ctx, profile, services, 5)
	if err != nil {
		return "", err
	}
	// If direct access deteriorated mid-test, a partial recovery must not
	// count as a win over the initial, healthier connection.
	changed := changedRoutes(plan, nil)
	jointRoutes := byRoute(joint)
	vsDirect := func(control probe.Report) bool {
		if revert {
			return tune.NoRegression(jointRoutes, control, routes)
		}
		return tune.ConfirmChanged(jointRoutes, control, routes, changed)
	}
	if !trial.preservesConnection(joint, services) ||
		!vsDirect(baseRoutes) || !vsDirect(byRoute(fresh)) ||
		(revert && (old == nil || !tune.ConfirmChanged(jointRoutes, byRoute(*trial.current), routes, changedRoutes(plan, original)))) ||
		(old != nil && !tune.ConfirmChanged(jointRoutes, byRoute(*old), routes, changedRoutes(plan, original))) {
		return "Повторный тест не подтвердил улучшение. Вернули прежние настройки.", nil
	}
	if allDirect {
		c.mu.Lock()
		defer c.mu.Unlock()
		if err = ctx.Err(); err != nil {
			return "", err
		}
		c.state.Busy = "committing"
		c.state.Best = Direct
		c.canRecover = false
		trial.proven = &joint
		committed = true
		return "Восстановлено прямое подключение. Профиль отключён.", nil
	}
	msg, err = c.commitPlan(ctx, plan, joint, trial, false)
	committed = err == nil
	return msg, err
}

func (c *Controller) commitPlan(ctx context.Context, plan profiles.Selection, joint probe.Report, trial *tuneTrial, remembered bool) (string, error) {
	c.mu.Lock()
	if ctx.Err() != nil {
		c.mu.Unlock()
		return "", ctx.Err()
	}
	select {
	case <-c.proc.Done():
		c.mu.Unlock()
		return "", errors.New("Стратегия остановилась во время проверки")
	default:
	}
	c.state.Busy = "committing"
	c.state.Plan = &plan
	c.state.Best = plan.Profile
	c.canRecover = true
	c.state.MemoryHit = remembered
	c.mu.Unlock()
	if !c.remember(plan) {
		return "Стратегия включена, но записать настройки на диск не удалось.", nil
	}
	trial.proven = &joint
	return "Автонастройка завершена. Проверенная стратегия включена и сохранена.", nil
}

func changedRoutes(plan profiles.Selection, original *profiles.Selection) []string {
	var changed []string
	for _, id := range profiles.RouteIDs(plan.Services) {
		before := Direct
		if original != nil {
			before = original.Route(id)
		}
		if plan.Route(id) != before {
			changed = append(changed, id)
		}
	}
	return changed
}
