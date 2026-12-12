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
	initial, current *probe.Report
	direct, proven   *probe.Report
	retryDNS         bool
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
	recheck := last.matches(r, dns, started)
	if recheck && c.sys.RetryDNSCleanup == nil {
		// Probe the running connection before stopping a single process or
		// replacing any rule. A cancelled check leaves existing streams alone.
		c.progress("Проверяем текущее подключение · 3 попытки")
		var sample probe.Report
		var err error
		profile := Direct
		if original == nil {
			sample, err = c.directBaseline(ctx, r.Services)
			if r.DNS == nil {
				trial.direct = &sample
			}
		} else {
			profile = original.Profile
			sample, err = c.probe(ctx, r.Services, 3)
		}
		if err != nil {
			return "", err
		}
		trial.initial, trial.current = &sample, &sample
		if tune.HealthyRecheck(sample, last.report, r.Services) {
			return c.keepConnection(ctx, last, profile, sample)
		}
	}

	var msg string
	var err error
	if r.DNS != nil {
		msg, err = c.optimizeNetwork(ctx, r, original, trial)
	} else {
		msg, err = c.optimize(ctx, r.Selection, original, trial)
	}
	if err != nil || trial.proven == nil || r.Network == nil || trial.retryDNS ||
		!reliableSample(*trial.proven) {
		return msg, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Do not retain a result for a different set restored after a trial.
	active := c.state.Active
	if ctx.Err() == nil && !c.stopPending && !c.savePending && c.sys.RetryDNSCleanup == nil &&
		(active == nil || profiles.Native(active.Profile) == profiles.Native(r.Profile) && sameServices(active.Services, r.Services)) {
		c.recent = &recentTune{at: started, network: *r.Network, browser: profiles.Native(r.Profile),
			services: slices.Clone(r.Services), remaining: remainingDNS(r, c.state.DNS), report: *trial.proven}
	}
	return msg, err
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

func (c *Controller) keepConnection(ctx context.Context, last *recentTune, profile string, sample probe.Report) (string, error) {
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
	c.state.QuickCheck, c.lastCheck = true, true
	c.recent = last
	return "Все адреса ответили без потерь. Профиль и DNS оставлены без изменений.", nil
}
