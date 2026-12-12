package catalog

import "context"

type priorPlanKey struct{}

// WithPreviousDNS narrows the first two-round comparison to providers which
// worked on this network. They must still beat today's system baseline. If
// either previous provider is no longer eligible, do a normal evaluation.
func WithPreviousDNS(ctx context.Context, previous Plan) context.Context {
	if len(previous) == 0 || previous.Validate() != nil {
		return ctx
	}
	return context.WithValue(ctx, priorPlanKey{}, previous)
}

func priorDNS(ctx context.Context) Plan {
	plan, _ := ctx.Value(priorPlanKey{}).(Plan)
	return plan
}

func (p Plan) retains(previous Plan, choices map[string]string) bool {
	for id, choice := range choices {
		before := previous[id]
		if choice != "auto" || before.Backup == "" {
			continue
		}
		after := p[id]
		if after.Provider != before.Provider || after.Backup != before.Backup {
			return false
		}
	}
	return true
}
