package app

import (
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"slices"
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

// Only the comparison uses fine-grained IDs. Keep the report in the
// controller, desktop protocol and saved measurements grouped by service.
func byRoute(r probe.Report) probe.Report {
	r.Results = slices.Clone(r.Results)
	for i, row := range r.Results {
		if row.Service == "ai" {
			r.Results[i].Service = profiles.AIRoute(row.Host)
		}
	}
	return r
}
