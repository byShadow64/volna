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

// Rank eligible resolvers by the slower of the two medians for the user's
// chosen services. Inactive categories retain the original median ordering.
func (job dnsTrial) focusLatency(categoryMs int) time.Duration {
	n := job.category.focus
	if n == 0 {
		return time.Duration(categoryMs) * time.Millisecond
	}
	first, _ := sampleMedian(job.round(0)[:n])
	second, _ := sampleMedian(job.round(1)[:n])
	return max(first, second)
}
