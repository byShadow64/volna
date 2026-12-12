package catalog

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/byShadow64/volna/internal/dnsroute"
)

const (
	maxConcurrent = 12
	lookupTimeout = 2 * time.Second
)

type measurement func(ctx context.Context, provider, host string) (time.Duration, bool)

func measure(ctx context.Context, provider, host string) (time.Duration, bool) {
	start := time.Now()
	// The duration returned by Lookup is the DNS record's TTL.
	ips, _, err := dnsroute.Lookup(ctx, provider, host)
	return time.Since(start), err == nil && len(ips) > 0
}

// Select returns a complete plan or nil. Only the two public sample names per
// selected category go to the requested providers, never the user's DNS history.
func Select(ctx context.Context, choices map[string]string) (Plan, error) {
	return selectWith(ctx, choices, measure)
}

type sampleResult struct {
	elapsed time.Duration
	ok      bool
}

func evaluate(provider string, samples []sampleResult) Result {
	r := Result{Provider: provider, Total: len(samples)}
	var total time.Duration
	for _, sample := range samples {
		if sample.ok {
			total += sample.elapsed
			r.Passed++
		}
	}
	// For one or two successes the median equals their mean.
	if r.Passed > 0 {
		median := total / time.Duration(r.Passed)
		r.Ms = max(1, int(median.Round(time.Millisecond).Milliseconds()))
	}
	return r
}

func selectWith(ctx context.Context, choices map[string]string, lookup measurement) (Plan, error) {
	if err := Validate(choices); err != nil {
		return nil, err
	}
	type trial struct {
		category Category
		provider string
		answers  [2]sampleResult
	}
	// Collect jobs before starting so each worker can write a distinct result.
	// Keep provider order stable, including when responses arrive out of order.
	var jobs []trial
	for _, c := range Categories {
		for _, provider := range providers {
			if choice := choices[c.ID]; choice == provider || choice == "auto" {
				jobs = append(jobs, trial{category: c, provider: provider})
			}
		}
	}

	var wg sync.WaitGroup
	slots := make(chan struct{}, maxConcurrent)
	// Schedule individual names within the same global limit. One blocked
	// provider should not cost two consecutive timeouts for a category.
schedule:
	for i := range jobs {
		job := &jobs[i]
		for j, host := range job.category.samples {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				break schedule
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				if ctx.Err() != nil {
					return
				}
				probeCtx, cancel := context.WithTimeout(ctx, lookupTimeout)
				defer cancel()
				elapsed, ok := lookup(probeCtx, job.provider, host)
				job.answers[j] = sampleResult{elapsed, ok && probeCtx.Err() == nil}
			}()
		}
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	plan := make(Plan, len(choices))
	for _, job := range jobs {
		current, candidate := plan[job.category.ID], evaluate(job.provider, job.answers[:])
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
		candidate := evaluate(job.provider, job.answers[:])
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
