package catalog

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/byShadow64/volna/internal/netguard"
)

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

type dnsTrial struct {
	category Category
	provider string // Empty only for the system baseline.
	answers  [4]sampleResult
}

func optimizeWith(ctx context.Context, choices map[string]string, doh measurement, resolve lookupIP) (Plan, error) {
	if err := Validate(choices); err != nil {
		return nil, err
	}
	var jobs []dnsTrial
	for _, c := range Categories {
		switch choice := choices[c.ID]; choice {
		case "":
			continue
		case "auto":
			jobs = append(jobs, dnsTrial{category: c})
			for _, id := range providers {
				jobs = append(jobs, dnsTrial{category: c, provider: id})
			}
		default:
			jobs = append(jobs, dnsTrial{category: c, provider: choice})
		}
	}

	// A second pass starts only after all first-pass lookups finish. This
	// prevents simultaneous requests for the same name being merged by Go.
	system := systemMeasurement(resolve)
	slots := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	for round := range 2 {
		for i := range jobs {
			job := &jobs[i]
			lookup := doh
			if job.provider == "" {
				lookup = system
			}
			for j, host := range job.category.samples {
				select {
				case slots <- struct{}{}:
				case <-ctx.Done():
					wg.Wait()
					return nil, ctx.Err()
				}
				wg.Go(func() {
					defer func() { <-slots }()
					if ctx.Err() == nil {
						job.answers[2*round+j] = sample(ctx, lookup, job.provider, host)
					}
				})
			}
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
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
		r := evaluate(job.provider, job.answers[:])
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
	return plan, nil
}

// Compare the same name within each round. A cold connection or a single
// cache hit can skew one comparison, so require a slowdown in both rounds.
func slower(old sampleResult, current time.Duration) bool {
	delta := current - old.elapsed
	return old.ok && delta >= 60*time.Millisecond && 4*delta >= old.elapsed
}

// A complete candidate improves availability if the OS missed any of the
// four lookups. Otherwise the gain must survive a repeat against warm caches.
func (job *dnsTrial) improves(before *dnsTrial) bool {
	for i := range 2 {
		a, b := job.answers[i].elapsed, job.answers[i+2].elapsed
		fast, slow := min(a, b), max(a, b)
		// Tolerate connection setup and ordinary jitter, but not a large
		// outlier for the same name hidden by a good overall median.
		if slow-fast > 250*time.Millisecond && slow > 4*fast {
			return false
		}
		// A gain or restored connectivity on the other name must not hide
		// a persistent regression on a name that already worked.
		if slower(before.answers[i], a) && slower(before.answers[i+2], b) {
			return false
		}
	}
	for _, a := range before.answers {
		if !a.ok {
			return true
		}
	}
	for i := 0; i < len(job.answers); i += 2 {
		old := evaluate("", before.answers[i:i+2]).Ms
		current := evaluate(job.provider, job.answers[i:i+2]).Ms
		if old-current < 20 || 4*(old-current) < old {
			return false
		}
	}
	return true
}
