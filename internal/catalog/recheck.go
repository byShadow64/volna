package catalog

import (
	"context"
	"maps"
)

type priorPlanKey struct{}

// WithPreviousDNS narrows the first two-round comparison to providers which
// worked on this network. They must still beat today's system baseline. If
// either previous provider is no longer eligible, do a normal evaluation.
func WithPreviousDNS(ctx context.Context, previous Plan) context.Context {
	if len(previous) == 0 || previous.Validate() != nil {
		return ctx
	}
	// Only a complete, validated automatic pair may narrow a new search.
	// Never carry an explicit choice into automatic measurements.
	pairs := maps.Clone(previous)
	maps.DeleteFunc(pairs, func(_ string, r Result) bool { return r.Backup == "" })
	return context.WithValue(ctx, priorPlanKey{}, pairs)
}

func priorDNS(ctx context.Context) Plan {
	plan, _ := ctx.Value(priorPlanKey{}).(Plan)
	return plan
}

// Expand a stale pair to the full provider list for that category only.
// A previous primary can still resolve every check yet run much slower
// than last time. Reconsider alternatives when latency rises by both 60 ms and 25%.
func (p Plan) recheck(previous Plan, choices map[string]string) map[string]string {
	retry := make(map[string]string)
	for id, before := range previous {
		if choices[id] != "auto" || before.Backup == "" {
			continue
		}
		after := p[id]
		delta := after.Ms - before.Ms
		if after.Provider != before.Provider || after.Backup != before.Backup ||
			(before.Ms > 0 && delta >= 60 && 4*delta >= before.Ms) {
			retry[id] = "auto"
		}
	}
	return retry
}
