package probe

import (
	"cmp"
	"context"
	"slices"
	"sync/atomic"
	"time"
)

// WithBatchHistory lets successive passes in one comparison start the
// longest checks first. Only the order changes, never the number of probes,
// the timeout of a request or the order of the public report. A new
// comparison starts without timing hints from a previous connection.
func WithBatchHistory(ctx context.Context) context.Context {
	return context.WithValue(ctx, batchHistoryKey{}, new(atomic.Pointer[durations]))
}

type batchHistoryKey struct{}
type durations map[endpoint]time.Duration

type batchTask struct {
	index int
	cost  time.Duration
}

// Use an immutable snapshot. The route can change between passes so earlier
// durations are just estimates, never evidence for accepting a result.
func schedule(ctx context.Context, selected []endpoint) ([]batchTask, *atomic.Pointer[durations]) {
	tasks := make([]batchTask, len(selected))
	for i := range tasks {
		tasks[i].index = i
	}
	history, _ := ctx.Value(batchHistoryKey{}).(*atomic.Pointer[durations])
	if history == nil || len(selected) <= concurrency {
		return tasks, nil
	}
	if previous := history.Load(); previous != nil {
		for i, target := range selected {
			tasks[i].cost = (*previous)[target]
		}
		slices.SortStableFunc(tasks, func(a, b batchTask) int { return cmp.Compare(b.cost, a.cost) })
	}
	return tasks, history
}
