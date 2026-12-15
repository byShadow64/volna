package catalog

import (
	"context"
	"slices"
	"time"

	"github.com/byShadow64/volna/internal/probe"
)

type serviceChecksKey struct{}

// WithServices prioritizes the selected sites in each category, then appends
// the standard samples. One lookup per name per round covers both lists.
// Store only a private snapshot. A concurrent tune must not change the
// category defaults or another request's expected validation count.
func WithServices(ctx context.Context, services []string) context.Context {
	hosts := probe.DNSHosts(ctx, services)
	checks := slices.Clone(Categories)
	for i, c := range checks {
		names := hosts[c.ID]
		if len(names) == 0 {
			continue
		}
		checks[i].focus = len(names)
		for _, name := range c.samples {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
		checks[i].samples = names
	}
	return context.WithValue(ctx, serviceChecksKey{}, checks)
}

func trialCategories(ctx context.Context) []Category {
	if checks, ok := ctx.Value(serviceChecksKey{}).([]Category); ok {
		return checks
	}
	return Categories
}

// Use the slower median of the selected names. If the system missed a
// selected name, four fast replies must not hide a consistently slow fifth
// one. Ignore isolated spikes and leave the displayed median unchanged.
func (job dnsTrial) focusLatency(before *dnsTrial, categoryMs int) (time.Duration, bool) {
	n := job.category.focus
	if n == 0 || before == nil {
		return time.Duration(categoryMs) * time.Millisecond, false
	}
	first, second := job.round(0)[:n], job.round(1)[:n]
	a, _ := sampleMedian(first)
	b, _ := sampleMedian(second)
	median := max(a, b)
	var recovery time.Duration
	for i := range n {
		if !before.round(0)[i].ok || !before.round(1)[i].ok {
			recovery = max(recovery, min(first[i].elapsed, second[i].elapsed))
		}
	}
	if slower(median, recovery) {
		return recovery, true
	}
	return median, false
}
