package app

import (
	"context"
	"slices"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

// An explicit quality check uses the live service set. It never updates
// saved symptoms, switches profiles, starts media or changes a DNS rule.
func (c *Controller) checkQuality(ctx context.Context, profile string, services []string) error {
	ctx, expanded := probe.QualityTargets(ctx, services)
	report, err := c.probe(ctx, expanded, 3)
	if err != nil {
		return err
	}
	if slices.Contains(services, "ai") {
		// Restore the service IDs used by the desktop and the exported report.
		report.Results = slices.Clone(report.Results)
		for i, row := range report.Results {
			if profiles.CategoryID(row.Service) == "ai" {
				report.Results[i].Service = "ai"
			}
		}
	}
	_, err = c.record(profile, report)
	return err
}
