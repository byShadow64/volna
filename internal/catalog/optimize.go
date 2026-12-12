package catalog

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/byShadow64/volna/internal/netguard"
)

// OptimizeTotal is the number of DNS replies required for two full rounds.
func OptimizeTotal(id string) int {
	for _, c := range Categories {
		if c.ID == id {
			return 2 * len(c.samples)
		}
	}
	return 0
}

// Optimize returns only the categories worth overriding. The caller excludes
// categories already covered by its own active DNS rules.
func Optimize(ctx context.Context, choices map[string]string) (Plan, error) {
	return optimizeWith(ctx, choices, measure, net.DefaultResolver.LookupNetIP)
}

type lookupIP func(context.Context, string, string) ([]netip.Addr, error)

func systemMeasurement(resolve lookupIP) measurement {
	return func(ctx context.Context, _, host string) (time.Duration, bool) {
		start := time.Now()
		// Avoid expanding a public hostname with local search suffixes.
		ips, err := resolve(ctx, "ip", host+".")
		elapsed := time.Since(start)
		if err != nil || len(ips) == 0 {
			return elapsed, false
		}
		for _, ip := range ips {
			if !netguard.Public(ip) {
				return elapsed, false
			}
		}
		return elapsed, true
	}
}

func optimizeWith(ctx context.Context, choices map[string]string, doh measurement, resolve lookupIP) (Plan, error) {
	jobs, err := collectTrials(ctx, choices, doh, systemMeasurement(resolve))
	if err != nil {
		return nil, err
	}

	baselines := make(map[string]*dnsTrial)
	eligible := make(map[string][]Result)
	for i := range jobs {
		job := &jobs[i]
		id := job.category.ID
		if job.provider == "" {
			baselines[id] = job
			continue
		}
		r := evaluate(job.provider, job.answers)
		if r.Passed != r.Total {
			continue
		}
		if before := baselines[id]; before != nil && !job.improves(before) {
			continue
		}
		eligible[id] = append(eligible[id], r)
	}
	plan := make(Plan, len(eligible))
	for id, results := range eligible {
		// Preserve provider order on ties. Manual choices have no alternate.
		slices.SortStableFunc(results, func(a, b Result) int { return a.Ms - b.Ms })
		best := results[0]
		if len(results) > 1 {
			best.Backup = results[1].Provider
		}
		plan[id] = best
	}
	if prior := priorDNS(ctx); !plan.retains(prior, choices) {
		return optimizeWith(context.WithValue(ctx, priorPlanKey{}, Plan(nil)), choices, doh, resolve)
	}
	return plan, nil
}

// Compare the same name within each round. A cold connection or a single
// cache hit can skew one comparison, so require a slowdown in both rounds.
func slower(old sampleResult, current time.Duration) bool {
	delta := current - old.elapsed
	return old.ok && delta >= 60*time.Millisecond && 4*delta >= old.elapsed
}

// A complete candidate improves availability if the OS missed any of the
// lookups. Otherwise the gain must survive a repeat against warm caches.
func (job *dnsTrial) improves(before *dnsTrial) bool {
	first, second := job.round(0), job.round(1)
	oldFirst, oldSecond := before.round(0), before.round(1)
	for i := range first {
		a, b := first[i].elapsed, second[i].elapsed
		fast, slow := min(a, b), max(a, b)
		// Tolerate connection setup and ordinary jitter, but not a large
		// outlier for the same name hidden by a good overall median.
		if slow-fast > 250*time.Millisecond && slow > 4*fast {
			return false
		}
		// A gain or restored connectivity on another name must not hide
		// a persistent regression on a name that already worked.
		if slower(oldFirst[i], a) && slower(oldSecond[i], b) {
			return false
		}
	}
	for _, a := range before.answers {
		if !a.ok {
			return true
		}
	}
	for round := range 2 {
		// Rounding each endpoint for display can move a measurement
		// across either threshold in both directions.
		old, _ := sampleMedian(before.round(round))
		current, _ := sampleMedian(job.round(round))
		if old-current < 20*time.Millisecond || 4*(old-current) < old {
			return false
		}
	}
	return true
}
