package app

import (
	"slices"
	"time"

	"github.com/byShadow64/volna/internal/probe"
)

// A successful health check can still reveal a sustained slowdown. Keep a
// rolling median per endpoint in this process only. Neither paths nor network
// names are collected. A generation change discards even the previous median.
type healthTarget struct{ service, host string }

type endpointLatency struct {
	history  []int
	verified bool
	slow     int
}

type latencyWatch struct {
	network int
	at      time.Time
	rows    map[healthTarget]endpointLatency
}

const (
	slowConfirmations = 3
	slowWindow        = 90 * time.Second
)

// A verified multi-round baseline can be used immediately. After a network
// change wait for at least three independent healthy observations instead.
func (h endpointLatency) degraded(ms int) bool {
	if len(h.history) == 0 || (!h.verified && len(h.history) < 3) {
		return false
	}
	values := slices.Clone(h.history)
	slices.Sort(values)
	baseline := values[len(values)/2]
	return ms-baseline >= max(150, baseline)
}

func (w *latencyWatch) observe(network int, report probe.Report, now time.Time) int {
	gap := now.Sub(w.at)
	if w.network != network || gap < 0 || gap > 20*time.Minute {
		w.rows = nil
	}
	next := make(map[healthTarget]endpointLatency, len(report.Results))
	count := 0
	for _, row := range report.Results {
		if !steadyService(report, row.Service) {
			continue
		}
		id := healthTarget{row.Service, row.Host}
		history := w.rows[id]
		if gap > slowWindow {
			history.slow = 0
		}
		if history.degraded(row.Ms) {
			// Do not teach the baseline that the spike we are investigating
			// is normal. Require three consecutive checks of this exact host.
			history.slow = min(slowConfirmations, history.slow+1)
			count = max(count, history.slow)
		} else {
			history.slow = 0
			if len(history.history) == 7 {
				history.history = history.history[1:]
			}
			history.history = append(history.history, row.Ms)
			history.verified = history.verified || row.Attempts >= 3
		}
		next[id] = history
	}
	*w = latencyWatch{network: network, at: now, rows: next}
	return count
}

// A secondary endpoint must never turn a sign-in, challenge, or regional
// refusal on a sibling host into an automatic change for that service.
func steadyService(report probe.Report, service string) bool {
	return !slices.ContainsFunc(report.Results, func(row probe.Result) bool {
		return row.Service == service && (!row.OK || row.Problem != "" || row.PolicyInterrupted ||
			row.Ms <= 0 || row.Attempts == 0 || row.Successes != row.Attempts)
	})
}

// The timer merely requests a check. Only a fresh three-round sample on the
// same network and endpoint can justify interrupting the existing session.
func (w *latencyWatch) confirmed(network *int, report probe.Report, now time.Time) []string {
	if network == nil || *network != w.network || now.Before(w.at) || now.Sub(w.at) > slowWindow {
		return nil
	}
	var affected []string
	for _, row := range report.Results {
		h := w.rows[healthTarget{row.Service, row.Host}]
		if row.Attempts == 3 && h.slow == slowConfirmations && h.degraded(row.Ms) &&
			steadyService(report, row.Service) && !slices.Contains(affected, row.Service) {
			affected = append(affected, row.Service)
		}
	}
	return affected
}

func (c *Controller) resetLatencyLocked() {
	c.latency = latencyWatch{}
	c.state.SlowChecks = 0
}

func (c *Controller) updateLatencyLocked(r Request, successful bool, now time.Time) {
	// Background checks carry the local address generation. Unwatched links,
	// interrupted work, route edits, and manual probes break the sequence.
	if r.Action == "check" && !r.Full && r.Network != nil && c.state.AutoManaged && successful && len(c.state.Measurements) == 1 {
		c.state.SlowChecks = c.latency.observe(*r.Network, c.state.Measurements[0].Report, now)
		return
	}
	c.resetLatencyLocked()
	if r.Action == "tune" && c.state.AutoManaged && successful && c.recent != nil {
		c.latency.observe(c.recent.network, c.recent.report, now)
	}
}
