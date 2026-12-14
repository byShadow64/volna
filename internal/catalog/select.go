package catalog

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/byShadow64/volna/internal/dnsroute"
)

const (
	maxConcurrent = 18
	lookupTimeout = 2 * time.Second
)

type measurement func(ctx context.Context, provider, host string) (time.Duration, bool)

func measure(ctx context.Context, provider, host string) (time.Duration, bool) {
	start := time.Now()
	// The duration returned by Lookup is the DNS record's TTL.
	ips, _, err := dnsroute.Lookup(ctx, provider, host)
	return time.Since(start), err == nil && len(ips) > 0
}

// Select returns a complete plan or nil. Only the fixed sample names
// of the selected categories go to the requested providers.
func Select(ctx context.Context, choices map[string]string) (Plan, error) {
	return selectWith(ctx, choices, measure)
}

type sampleResult struct {
	elapsed time.Duration
	ok      bool
}

func sample(ctx context.Context, lookup measurement, provider, host string) (result sampleResult, timedOut bool) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	elapsed, ok := lookup(ctx, provider, host)
	err := ctx.Err()
	return sampleResult{elapsed, ok && err == nil}, err == context.DeadlineExceeded
}

func sampleMedian(samples []sampleResult) (time.Duration, int) {
	times := make([]time.Duration, 0, len(samples))
	for _, sample := range samples {
		if sample.ok {
			times = append(times, sample.elapsed)
		}
	}
	n := len(times)
	if n == 0 {
		return 0, 0
	}
	slices.Sort(times)
	return (times[(n-1)/2] + times[n/2]) / 2, n
}

func evaluate(provider string, samples []sampleResult) Result {
	median, passed := sampleMedian(samples)
	r := Result{Provider: provider, Total: len(samples), Passed: passed}
	if r.Passed > 0 {
		r.Ms = max(1, int(median.Round(time.Millisecond).Milliseconds()))
	}
	return r
}

// Ping measures three real DoH lookups per provider, independent of the
// selected categories. Run providers in parallel and their attempts in order.
func Ping(ctx context.Context) ([]Result, error) {
	return pingWith(ctx, measure)
}

func pingWith(ctx context.Context, lookup measurement) ([]Result, error) {
	results := make([]Result, len(providers))
	slots := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	for i, provider := range providers {
		wg.Go(func() {
			var attempts [3]sampleResult
			for j := range attempts {
				// Rejoin the queue between attempts. Start the timeout only
				// once we can send, so slow providers cannot bias later ones.
				select {
				case slots <- struct{}{}:
				case <-ctx.Done():
					return
				}
				if ctx.Err() == nil {
					attempts[j], _ = sample(ctx, lookup, provider, "example.com")
				}
				<-slots
			}
			results[i] = evaluate(provider, attempts[:])
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

type dnsTrial struct {
	category Category
	provider string // Empty only for the system baseline.
	answers  []sampleResult
	expired  *atomic.Bool // Only for automatic trials that require every answer.
}

func (job dnsTrial) round(index int) []sampleResult {
	n := len(job.category.samples)
	return job.answers[index*n : (index+1)*n]
}

// Select measures once. Optimize provides a system baseline and confirms
// eligible candidates in a second pass. Explicit choices never query the system or
// another provider, even in the confirmation round.
func collectTrials(ctx context.Context, choices map[string]string, doh, system measurement) ([]dnsTrial, error) {
	if err := Validate(choices); err != nil {
		return nil, err
	}
	rounds := 1
	categories := Categories
	if system != nil {
		rounds = 2
		categories = trialCategories(ctx)
	}
	// Keep provider order stable, including when responses arrive out of order.
	var jobs []dnsTrial
	for _, c := range categories {
		add := func(provider string) {
			job := dnsTrial{category: c, provider: provider, answers: make([]sampleResult, rounds*len(c.samples))}
			if system != nil && provider != "" && choices[c.ID] == "auto" {
				job.expired = new(atomic.Bool)
			}
			jobs = append(jobs, job)
		}
		switch choice := choices[c.ID]; choice {
		case "":
			continue
		case "auto":
			if system != nil {
				add("")
			}
			previous := priorDNS(ctx)[c.ID]
			for _, id := range autoProviders {
				if system != nil && previous.Backup != "" && previous.Provider != id && previous.Backup != id {
					continue
				}
				add(id)
			}
		default:
			add(choice)
		}
	}

	// Finish each round before repeating a name so Go cannot merge two
	// concurrent lookups into one. All categories share the same limit.
	if err := measureRound(ctx, jobs, 0, doh, system); err != nil {
		return nil, err
	}
	if system == nil {
		return jobs, nil
	}
	var confirm, deferred []dnsTrial
	baseline := make(map[string]dnsTrial)
	for _, job := range jobs {
		id := job.category.ID
		if job.provider == "" {
			baseline[id] = job // always inserted before candidates
		} else if choices[id] == "auto" {
			if !allPassed(job.round(0)) {
				// Even one missed name rules out both primary and backup.
				continue
			}
			if before := baseline[id]; allPassed(before.round(0)) && !job.faster(before, 0) {
				// The first pass has already ruled out a latency win. Only
				// a system failure in the next pass could change that.
				deferred = append(deferred, job)
				continue
			}
		}
		// Never skip the baseline or a manual provider.
		confirm = append(confirm, job)
	}
	if err := measureRound(ctx, confirm, 1, doh, system); err != nil {
		return nil, err
	}
	deferred = slices.DeleteFunc(deferred, func(job dnsTrial) bool {
		return allPassed(baseline[job.category.ID].round(1))
	})
	if len(deferred) > 0 {
		if err := measureRound(ctx, deferred, 1, doh, system); err != nil {
			return nil, err
		}
	}
	return jobs, nil
}

func allPassed(answers []sampleResult) bool {
	return !slices.ContainsFunc(answers, func(a sampleResult) bool { return !a.ok })
}

func measureRound(ctx context.Context, jobs []dnsTrial, round int, doh, system measurement) error {
	slots := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	// Give every provider/category its first sample before queueing second
	// samples. Do not wait between samples when there are free slots.
	n := 0
	for _, job := range jobs {
		n = max(n, len(job.category.samples))
	}
	for j := range n {
		for _, job := range jobs {
			if j >= len(job.category.samples) {
				continue
			}
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				wg.Wait()
				return ctx.Err()
			}
			wg.Go(func() {
				defer func() { <-slots }()
				// A timeout makes this automatic candidate ineligible.
				// Finish any in-flight requests but skip unsent work for
				// this pair only. A preview still needs partial results.
				if ctx.Err() != nil || job.expired != nil && job.expired.Load() {
					return
				}
				lookup := doh
				if job.provider == "" {
					lookup = system
				}
				answer, timedOut := sample(ctx, lookup, job.provider, job.category.samples[j])
				job.round(round)[j] = answer
				if timedOut && job.expired != nil {
					job.expired.Store(true)
				}
			})
		}
	}
	wg.Wait()
	return ctx.Err()
}

func selectWith(ctx context.Context, choices map[string]string, lookup measurement) (Plan, error) {
	jobs, err := collectTrials(ctx, choices, lookup, nil)
	if err != nil {
		return nil, err
	}
	plan := make(Plan, len(choices))
	for _, job := range jobs {
		current, candidate := plan[job.category.ID], evaluate(job.provider, job.answers)
		if candidate.Passed > current.Passed || candidate.Passed == current.Passed && candidate.Ms < current.Ms {
			plan[job.category.ID] = candidate
		}
	}
	// A backup is eligible only when it resolved every sample for that
	// category. Never share manual requests with another provider.
	backups := make(Plan, len(choices))
	for _, job := range jobs {
		id := job.category.ID
		if choices[id] != "auto" || plan[id].Provider == job.provider {
			continue
		}
		candidate := evaluate(job.provider, job.answers)
		if candidate.Passed == candidate.Total && (backups[id].Provider == "" || candidate.Ms < backups[id].Ms) {
			backups[id] = candidate
		}
	}
	for id, backup := range backups {
		primary := plan[id]
		primary.Backup = backup.Provider
		plan[id] = primary
	}
	for _, c := range Categories {
		if choice := choices[c.ID]; choice != "" && plan[c.ID].Passed == 0 {
			if choice == "auto" {
				return nil, fmt.Errorf("Для категории «%s» ни один DNS-сервер не вернул адреса. Настройки не изменены", c.Name)
			}
			return nil, fmt.Errorf("DNS-сервер %s не вернул адреса для категории «%s». Попробуйте автоматический подбор", choice, c.Name)
		}
	}
	return plan, nil
}
