package catalog

import (
	"cmp"
	"context"
	"maps"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/byShadow64/volna/internal/netguard"
)

// OptimizeTotal is the number of DNS replies required for two full rounds.
func OptimizeTotal(ctx context.Context, id string) int {
	for _, c := range trialCategories(ctx) {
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
	type candidate struct {
		result  Result
		focus   time.Duration
		delayed bool
	}
	eligible := make(map[string][]candidate)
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
		before := baselines[id]
		if before != nil && !job.improves(before) {
			continue
		}
		focus, delayed := job.focusLatency(before, r.Ms)
		eligible[id] = append(eligible[id], candidate{r, focus, delayed})
	}
	plan := make(Plan, len(eligible))
	for id, results := range eligible {
		// Preserve provider order on ties. Manual choices have no alternate.
		slices.SortStableFunc(results, func(a, b candidate) int {
			return cmp.Or(cmp.Compare(a.focus, b.focus), cmp.Compare(a.result.Ms, b.result.Ms))
		})
		// When the known primary and backup both pass every fresh check,
		// a tiny timing reversal shouldn't swap a healthy pair and trigger
		// a new search. Require the same meaningful gain as for system DNS.
		if old := priorDNS(ctx)[id]; len(results) == 2 && old.Provider == results[1].result.Provider &&
			old.Backup == results[0].result.Provider && !latencyWin(results[1].focus, results[0].focus) {
			results[0], results[1] = results[1], results[0]
		}
		best := results[0].result
		if len(results) > 1 {
			best.Backup = results[1].result.Provider
		}
		plan[id] = best
	}
	previous := priorDNS(ctx)
	retry := plan.recheck(previous, choices)
	// Neither member of this remembered pair was prompt on the failed
	// names. Reopen just that category even if its median hasn't changed.
	for id, results := range eligible {
		if previous[id].Backup != "" && choices[id] == "auto" && len(results) == 2 &&
			results[0].delayed && results[1].delayed {
			retry[id] = "auto"
		}
	}
	if len(retry) > 0 {
		// A stale hint in one category cannot invalidate other categories'
		// fresh results or cause manual selections to be queried twice.
		full, err := optimizeWith(context.WithValue(ctx, priorPlanKey{}, Plan(nil)), retry, doh, resolve)
		if err != nil {
			return nil, err
		}
		for id := range retry {
			delete(plan, id)
		}
		maps.Copy(plan, full)
	}
	return plan, nil
}

// Compare the same name within each round. A cold connection or a single
// cache hit can skew one comparison, so require a slowdown in both rounds.
func slower(old, current time.Duration) bool {
	delta := current - old
	return delta >= 60*time.Millisecond && 4*delta >= old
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
		if oldFirst[i].ok && oldSecond[i].ok && slower(oldFirst[i].elapsed, a) && slower(oldSecond[i].elapsed, b) {
			return false
		}
	}
	return !allPassed(before.answers) || job.faster(*before, 0) && job.faster(*before, 1)
}

// Rounding each endpoint for display can move a measurement across either
// threshold. The initial screening and final decision use exact timings.
func (job dnsTrial) faster(before dnsTrial, round int) bool {
	old, _ := sampleMedian(before.round(round))
	current, _ := sampleMedian(job.round(round))
	return latencyWin(old, current)
}

func latencyWin(old, current time.Duration) bool {
	return old-current >= 20*time.Millisecond && 4*(old-current) >= old
}
