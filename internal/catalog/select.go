package catalog

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/byShadow64/volna/internal/dnsroute"
)

const (
	maxConcurrent = 6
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

func evaluate(ctx context.Context, provider string, samples [2]string, lookup measurement) Result {
	r := Result{Provider: provider, Total: len(samples)}
	var total time.Duration
	for _, host := range samples {
		if ctx.Err() != nil {
			break
		}
		probeCtx, cancel := context.WithTimeout(ctx, lookupTimeout)
		elapsed, ok := lookup(probeCtx, provider, host)
		if ok && probeCtx.Err() == nil {
			total += elapsed
			r.Passed++
		}
		cancel()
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
		result   Result
	}
	// Collect jobs before starting so each worker can write a distinct result.
	// Keep provider order stable, including when responses arrive out of order.
	var jobs []trial
	for _, c := range Categories {
		for _, provider := range providers {
			if choice := choices[c.ID]; choice == provider || choice == "auto" {
				jobs = append(jobs, trial{category: c, result: Result{Provider: provider}})
			}
		}
	}

	var wg sync.WaitGroup
	slots := make(chan struct{}, maxConcurrent)
	for i := range jobs {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Add(1)
		go func(job *trial) {
			defer wg.Done()
			defer func() { <-slots }()
			job.result = evaluate(ctx, job.result.Provider, job.category.samples, lookup)
		}(&jobs[i])
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	plan := make(Plan, len(choices))
	for _, job := range jobs {
		current, candidate := plan[job.category.ID], job.result
		if candidate.Passed > current.Passed || candidate.Passed == current.Passed && candidate.Ms < current.Ms {
			plan[job.category.ID] = candidate
		}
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
