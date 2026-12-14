package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/tune"
)

// The window starts with a full evaluation. Fast checks never extend it or
// replace the reference sample, so small slowdowns cannot accumulate unseen.
const recheckWindow = 10 * time.Minute

type recentTune struct {
	at        time.Time
	network   int
	key       string
	symptoms  map[string]string
	browser   bool
	services  []string
	remaining map[string]string
	report    probe.Report
}

// TuneZones omits categories already active. Keep only the remaining choices,
// so an accepted DNS rule does not itself invalidate the next request.
func remainingDNS(r Request, active catalog.Plan) map[string]string {
	choices := maps.Clone(r.DNS)
	for id := range active {
		delete(choices, id)
	}
	return choices
}

func (last *recentTune) matches(r Request, active catalog.Plan, now time.Time) bool {
	if last == nil || r.Full || r.Network == nil || *r.Network != last.network ||
		last.key != r.NetworkKey || !maps.Equal(last.symptoms, r.Symptoms) ||
		now.Before(last.at) || now.Sub(last.at) >= recheckWindow ||
		profiles.Native(r.Profile) != last.browser ||
		!maps.Equal(last.remaining, remainingDNS(r, active)) {
		return false
	}
	return sameServices(last.services, r.Services)
}

// Validated selections contain no duplicate services.
func sameServices(a, b []string) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(id string) bool { return !slices.Contains(b, id) })
}

// Hold the user's original measurement across both DNS and profile changes.
// The sample after the DNS switch is also relevant to the combined result.
type tuneTrial struct {
	entries          []string
	initial, current *probe.Report
	direct, proven   *probe.Report
	retryDNS         bool
	memory           *networkRecord
	repair           []string
}

func (t *tuneTrial) preservesConnection(joint probe.Report, services []string) bool {
	return (t.initial == nil || tune.NoRegression(joint, *t.initial, services)) &&
		(t.current == nil || t.current == t.initial || tune.NoRegression(joint, *t.current, services))
}

func (c *Controller) autoTune(ctx context.Context, r Request, original *profiles.Selection) (string, error) {
	started := time.Now()
	c.mu.Lock()
	last, dns := c.recent, c.state.DNS
	c.recent = nil
	c.mu.Unlock()

	trial := new(tuneTrial)
	slowdownOnly := false
	recheck := last.matches(r, dns, started)
	if !recheck && !c.sys.Proxy && !c.savePending && c.sys.RetryDNSCleanup == nil {
		trial.memory = c.sys.Memory.lookup(r, started)
	}
	recalled := trial.memory.sameRoutes(r, original) && sameProviders(trial.memory.DNS, dns)
	if (recheck || recalled || r.Repair) && c.sys.RetryDNSCleanup == nil {
		// Probe the running connection before stopping a single process or
		// replacing any rule. A cancelled check leaves existing streams alone.
		c.progress("Проверяем текущее подключение · 3 попытки")
		var sample probe.Report
		var err error
		profile := Direct
		if original == nil {
			sample, err = c.directBaseline(ctx, r.Services)
			trial.direct = &sample
		} else {
			profile = original.Profile
			sample, err = c.probe(ctx, r.Services, 3)
		}
		if err != nil {
			return "", err
		}
		trial.initial, trial.current = &sample, &sample
		if recheck && tune.HealthyRecheck(sample, last.report, r.Services) {
			return c.keepConnection(ctx, last, profile, sample, false)
		}
		if recalled && trial.memory.healthy(sample, r.Services) {
			return c.keepConnection(ctx, makeRecent(started, r, dns, sample), profile, sample, true)
		}
		if r.Repair {
			trial.repair = failedServices(sample, r.Services)
			if len(trial.repair) == 0 {
				trial.repair = c.latency.confirmed(r.Network, sample, time.Now())
				slowdownOnly = len(trial.repair) > 0
			}
			if len(trial.repair) == 0 {
				// The problem cleared or only an application/region policy
				// remains. Never interrupt a session in either case.
				return c.keepConnection(ctx, nil, profile, sample, false)
			}
		}
	}

	var msg string
	var err error
	// Do not change category-wide DNS on latency alone. Only compare routes
	// for the affected services and require the existing joint confirmation.
	if r.DNS != nil && !slowdownOnly {
		msg, err = c.optimizeNetwork(ctx, r, original, trial)
	} else {
		msg, err = c.optimize(ctx, r.Selection, original, trial)
	}
	if err == nil && ctx.Err() == nil {
		c.publishImpact(r, original, trial, !sameProviders(dns, c.state.DNS), started)
	}
	if err != nil || trial.proven == nil || trial.retryDNS || !reliableSample(*trial.proven) {
		return msg, err
	}
	c.mu.Lock()
	state := c.state
	active := state.Active
	valid := ctx.Err() == nil && !c.stopPending && !c.savePending && c.sys.RetryDNSCleanup == nil &&
		(active == nil || profiles.Native(active.Profile) == profiles.Native(r.Profile) && sameServices(active.Services, r.Services))
	if valid {
		c.recent = makeRecent(started, r, state.DNS, *trial.proven)
		c.state.Busy = "committing"
	}
	c.mu.Unlock()
	if valid && !c.sys.Proxy && !state.MemoryHit {
		if err := c.sys.Memory.save(r, state, *trial.proven, started); err != nil {
			msg += "\nНе удалось сохранить историю сети"
		}
	}
	return msg, err
}

func makeRecent(at time.Time, r Request, dns catalog.Plan, report probe.Report) *recentTune {
	if r.Network == nil {
		return nil
	}
	return &recentTune{at: at, network: *r.Network, key: r.NetworkKey, browser: profiles.Native(r.Profile),
		services: slices.Clone(r.Services), remaining: remainingDNS(r, dns), symptoms: maps.Clone(r.Symptoms), report: report}
}

func failedServices(report probe.Report, services []string) []string {
	var failed []string
	for _, id := range services {
		if slices.ContainsFunc(report.Results, func(row probe.Result) bool {
			return row.Service == id && repairable(row) && (!row.OK || row.Attempts != row.Successes)
		}) {
			failed = append(failed, id)
		}
	}
	return failed
}

func sameProviders(a, b catalog.Plan) bool {
	return maps.EqualFunc(a, b, func(x, y catalog.Result) bool { return x.Provider == y.Provider && x.Backup == y.Backup })
}

func reliableSample(report probe.Report) bool {
	if report.Total == 0 || report.Passed != report.Total {
		return false
	}
	for _, row := range report.Results {
		if row.Attempts < 3 || row.Successes != row.Attempts {
			return false
		}
	}
	return true
}

func (c *Controller) keepConnection(ctx context.Context, last *recentTune, profile string, sample probe.Report, remembered bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if c.proc != nil {
		select {
		case <-c.proc.Done():
			return "", errors.New("Движок остановился во время проверки")
		default:
		}
	}
	c.state.Busy = "committing"
	c.state.Measurements = []Measurement{{Profile: profile, Report: sample}}
	c.state.QuickCheck, c.lastCheck, c.state.MemoryHit = true, true, remembered
	c.recent = last
	if !reliableSample(sample) {
		return "Сетевой сбой не подтвердился. Подключение оставлено без изменений.", nil
	}
	return "Все адреса ответили без потерь. Профиль и DNS оставлены без изменений.", nil
}
