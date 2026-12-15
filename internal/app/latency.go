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

// ConnectionRisk is a hint to repeat an automatic check sooner. Misses count
// failed service probes, never UDP packet loss. Neither signal is evidence for
// changing a profile. Only confirmed() and the existing failure checks are.
type ConnectionRisk struct {
	Kind       string `json:"kind"`
	Service    string `json:"service"`
	Host       string `json:"host"`
	Samples    int    `json:"samples"`
	Misses     int    `json:"misses,omitempty"`
	BaselineMs int    `json:"baselineMs,omitempty"`
	RecentMs   int    `json:"recentMs,omitempty"`
}

// Each check contributes one observation, including the verified tune used
// as a starting point. Newest first, positive milliseconds for a response,
// -1 for a transport failure, 0 for an unused slot.
type riskWindow [5]int

func trendSample(row probe.Result) int {
	if !row.PolicyInterrupted && row.Attempts > 0 {
		if row.OK && row.Problem == "" && row.Ms > 0 && row.Successes == row.Attempts {
			return row.Ms
		}
		if !row.OK && row.Attempts == 1 && row.Successes == 0 {
			switch row.Problem {
			case "network", "dns", "timeout":
				return -1
			}
		}
	}
	return 0
}

func (h riskWindow) warning(id healthTarget) *ConnectionRisk {
	var samples, misses int
	for _, v := range h {
		if v != 0 {
			samples++
		}
		if v < 0 {
			misses++
		}
	}
	// Two recent errors can matter even if a single retry succeeds.
	// Two consecutive successes clear the warning.
	if misses >= 2 && (h[0] < 0 || h[1] < 0) {
		return &ConnectionRisk{Kind: "misses", Service: id.service, Host: id.host, Samples: samples, Misses: misses}
	}
	// Two distinct increases guard against a flat series and one spike.
	// Each step must add at least 20 ms AND 20% of the starting value.
	// The total increase must be at least 60 ms AND 50% of that value.
	a, b, c := h[2], h[1], h[0]
	if a > 0 && min(b-a, c-b) >= max(20, (a+4)/5) && c-a >= max(60, (a+1)/2) {
		return &ConnectionRisk{Kind: "latency", Service: id.service, Host: id.host, Samples: 3, BaselineMs: a, RecentMs: c}
	}
	return nil
}

type endpointLatency struct {
	history  []int
	verified bool
	slow     int
}

type latencyWatch struct {
	network      int
	at           time.Time
	rows         map[healthTarget]endpointLatency
	trends       map[healthTarget]riskWindow
	risk         *ConnectionRisk
	misses       map[healthTarget]missWindow
	intermittent bool
	outageChecks int
}

const (
	slowConfirmations = 3
	slowWindow        = 90 * time.Second
	trendGap          = 8 * time.Minute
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
	if w.network != network || gap < 0 || gap > trendGap {
		w.trends = nil
	}
	w.observeTrends(report)
	if w.network != network || gap < 0 || gap > slowWindow {
		w.misses = nil
		w.outageChecks = 0
	}
	if sharedOutage(report) {
		w.outageChecks = min(3, w.outageChecks+1)
	} else {
		w.outageChecks = 0
	}
	w.observeFailures(report)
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
	w.network, w.at, w.rows = network, now, next
	return count
}

func (w *latencyWatch) observeTrends(report probe.Report) {
	// A browser challenge, certificate issue, cancelled or ambiguous
	// measurement invalidates the service, including its sibling hosts.
	exclude := make(map[string]bool)
	for _, row := range report.Results {
		if trendSample(row) == 0 {
			exclude[row.Service] = true
		}
	}
	next := make(map[healthTarget]riskWindow, len(report.Results))
	var best *ConnectionRisk
	for _, row := range report.Results {
		if exclude[row.Service] {
			continue
		}
		id := healthTarget{row.Service, row.Host}
		h := w.trends[id]
		copy(h[1:], h[:])
		h[0] = trendSample(row)
		next[id] = h
		// Prefer repeated failures, then the largest latency increase.
		r := h.warning(id)
		if r != nil && (best == nil || r.Misses > best.Misses ||
			r.Misses == best.Misses && r.RecentMs-r.BaselineMs > best.RecentMs-best.BaselineMs) {
			best = r
		}
	}
	w.trends, w.risk = next, best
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
			steadyService(report, row.Service) && !slices.Contains(affected, resultRoute(row)) {
			affected = append(affected, resultRoute(row))
		}
	}
	return affected
}

// A link can be up before its upstream is ready, especially after sleep.
// Defer once only for a simultaneous transport outage across services.
// DNS-specific failures still get the normal DNS recovery opportunity.
func sharedOutage(report probe.Report) bool {
	multiple := false
	for _, row := range report.Results {
		if row.Attempts != 1 || row.Successes != 0 || row.OK || row.PolicyInterrupted ||
			(row.Problem != "network" && row.Problem != "timeout") {
			return false
		}
		multiple = multiple || row.Service != report.Results[0].Service
	}
	return multiple
}

// A gap, a different network, an ambiguous response or an omitted host
// breaks the sequence. A multi-round tune is not a background observation.
type missWindow [5]bool

func (w *latencyWatch) alternating(id healthTarget) bool {
	if w.misses[id] != (missWindow{true, false, true, false, true}) {
		return false
	}
	// Count only transport errors separated by clean responses. observeTrends
	// also excludes a service with policy or ambiguous replies on sibling hosts.
	h := w.trends[id]
	return h[0] < 0 && h[1] > 0 && h[2] < 0 && h[3] > 0 && h[4] < 0
}

func (w *latencyWatch) observeFailures(report probe.Report) {
	next := make(map[healthTarget]missWindow)
	w.intermittent = false
	for _, row := range report.Results {
		if row.Attempts != 1 || !repairable(row) || (row.OK && trendSample(row) <= 0) || (!row.OK && row.Successes != 0) {
			continue
		}
		id := healthTarget{row.Service, row.Host}
		h := w.misses[id]
		copy(h[1:], h[:])
		h[0] = !row.OK
		next[id] = h
	}
	w.misses = next
	for id := range next {
		if w.alternating(id) {
			w.intermittent = true
			break
		}
	}
}

// Reconfirm the very same endpoint that triggered the check. A new failure
// elsewhere during the three-round control is not evidence for a new repair.
func (w *latencyWatch) confirmedFailures(network *int, report probe.Report, services []string, now time.Time) []string {
	if network == nil || *network != w.network || now.Before(w.at) || now.Sub(w.at) > slowWindow {
		return nil
	}
	var failed []string
	for _, row := range report.Results {
		if !slices.Contains(services, row.Service) || !w.recurringFailure(row) {
			continue
		}
		route := resultRoute(row)
		if !slices.Contains(failed, route) {
			failed = append(failed, route)
		}
	}
	return failed
}

func (w *latencyWatch) recurringFailure(row probe.Result) bool {
	if row.Attempts != 3 || !repairable(row) || row.Successes >= row.Attempts {
		return false
	}
	id := healthTarget{row.Service, row.Host}
	h := w.misses[id]
	return h[0] && h[1] || row.Successes <= 1 && w.alternating(id)
}

func (c *Controller) resetLatencyLocked() {
	c.latency = latencyWatch{}
	c.state.SlowChecks = 0
	c.state.NetworkSettling = false
	c.state.Intermittent = false
	c.state.Risk = nil
}

func (c *Controller) updateLatencyLocked(r Request, successful bool, now time.Time) {
	// A read-only DNS diagnostic neither invalidates evidence nor refreshes
	// its timestamp. The next observation still enforces the network and age.
	if c.state.AutoManaged && !c.stopPending && (r.Action == "dns-test" || r.Action == "dns-ping" || r.Action == "dns-port") {
		return
	}
	// Background checks carry the local address generation. Unwatched links,
	// interrupted work, route edits, and manual probes break the sequence.
	if r.Action == "check" && !r.Full && r.Network != nil && c.state.AutoManaged && successful && len(c.state.Measurements) == 1 {
		c.state.SlowChecks = c.latency.observe(*r.Network, c.state.Measurements[0].Report, now)
		c.state.Risk = c.latency.risk
		c.state.Intermittent = c.latency.intermittent
		c.state.NetworkSettling = c.latency.outageChecks == 2
		if c.state.SlowChecks != 0 || c.state.Risk != nil || !c.recent.healthyObservation(r, c.state.Measurements[0].Report, now) {
			c.recent = nil
		}
		return
	}
	c.resetLatencyLocked()
	if r.Action == "check" {
		c.recent = nil
	}
	if r.Action == "tune" && c.state.AutoManaged && successful && c.recent != nil {
		c.latency.observe(c.recent.network, c.recent.report, now)
	}
}
