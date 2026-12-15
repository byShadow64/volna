package app

import (
	"slices"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

// A partial set must not silently inherit another site's winning route.
func completeAI(r probe.Report) bool {
	seen := map[string]bool{}
	for _, row := range r.Results {
		if row.Service != "ai" {
			continue
		}
		id := profiles.AIRoute(row.Host)
		if id == "" || seen[id] {
			return false
		}
		seen[id] = true
	}
	return len(seen) == len(profiles.RouteIDs([]string{"ai"}))
}

// Grouped AI sites share a report and a DNS category, but their routes
// can be selected and repaired independently.
func resultRoute(row probe.Result) string {
	if row.Service == "ai" {
		return profiles.AIRoute(row.Host)
	}
	return row.Service
}

// Split a copy for route comparisons. Keep the report in the
// controller, desktop protocol and saved measurements grouped by service.
func byRoute(r probe.Report) probe.Report {
	r.Results = slices.Clone(r.Results)
	for i, row := range r.Results {
		r.Results[i].Service = resultRoute(row)
	}
	return r
}
