// Package tune chooses a measured profile for each service. Only the final
// joint measurement can confirm an improvement over the original setup.
package tune

import (
	"slices"
	"strings"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

// Choose returns a candidate index, or -1 to keep the baseline. Reports may
// contain other services because each candidate is measured only once.
func Choose(baseline probe.Report, candidates []probe.Report, service string) int {
	before := hosts(baseline, service)
	entry := entryHost(service)
	var options []score
	for i, candidate := range candidates {
		after := hosts(candidate, service)
		s, safe := assess(before, after)
		if safe && s.gain {
			if page := after[entry]; page.working {
				s.entryRate = page.rate
			}
			s.index, s.endpoints = i, after
			options = append(options, s)
		}
	}
	if len(options) == 0 {
		return -1
	}

	// Anchor each jitter margin to the best comparable observation. Comparing
	// only adjacent candidates can accumulate several small tail regressions.
	reliable := slices.MaxFunc(options, score.compareReliability)
	options = slices.DeleteFunc(options, func(s score) bool { return s.compareReliability(reliable) < 0 })
	tail := slices.MinFunc(options, func(a, b score) int { return a.worstTail - b.worstTail }).worstTail
	options = slices.DeleteFunc(options, func(s score) bool { return exceedsTailMargin(s.worstTail, tail) })
	options = preferConsistentTails(options)
	median := slices.MinFunc(options, func(a, b score) int { return a.meanMedian - b.meanMedian }).meanMedian
	// Preserve caller order when the faster median is inside the noise floor.
	options = slices.DeleteFunc(options, func(s score) bool { return s.meanMedian-median >= max(25, s.meanMedian/10) })
	return options[0].index
}

func exceedsTailMargin(tail, best int) bool {
	return tail-best >= max(100, best/5)
}

// One slow asset can set the same worst time for every route, hiding
// individual spikes elsewhere. Compare each shared, equally reliable host
// with its best remaining time. If no route stays inside all margins,
// preserve the original median comparison across the tied routes.
func preferConsistentTails(options []score) []score {
	if len(options) < 2 || options[0].working < 2 {
		return options
	}
	best := make(map[string]int)
nextHost:
	for host, first := range options[0].endpoints {
		if !first.working {
			continue
		}
		tail := first.tail
		for _, option := range options[1:] {
			row := option.endpoints[host]
			if row.rate != first.rate {
				continue nextHost
			}
			tail = min(tail, row.tail)
		}
		best[host] = tail
	}
	spiky := func(s score) bool {
		for host, tail := range best {
			if exceedsTailMargin(s.endpoints[host].tail, tail) {
				return true
			}
		}
		return false
	}
	if slices.ContainsFunc(options, func(s score) bool { return !spiky(s) }) {
		return slices.DeleteFunc(options, spiky)
	}
	return options
}

// Reuse the service catalogue for both individual selections and the
// per-provider routes of the saved AI group. The default "ai" route and
// the group's homepage both refer to ChatGPT.
func entryHost(service string) string {
	home := profiles.Home(strings.TrimPrefix(service, "ai-"))
	host, _, _ := strings.Cut(strings.TrimPrefix(home, "https://"), "/")
	return host
}

// EntryReached records a usable homepage during screening. If a candidate
// was chosen for that page, a different asset cannot confirm its recovery.
func EntryReached(r probe.Report, service string) bool {
	host := entryHost(service)
	return host != "" && hosts(r, service)[host].working
}

// Confirm requires a real gain for at least one requested service. Any
// regression or missing measurement across the selected set vetoes it.
func Confirm(candidate, baseline probe.Report, services []string) bool {
	return ConfirmChanged(candidate, baseline, services, services)
}

// ConfirmChanged guards every selected service but credits gains only to
// routes that actually changed. A recovering direct connection must not
// accidentally justify switching an unrelated service to a new profile.
func ConfirmChanged(candidate, baseline probe.Report, services, changed []string) bool {
	improved := false
	for _, service := range services {
		s, safe := assess(hosts(baseline, service), hosts(candidate, service))
		if !safe {
			return false
		}
		improved = improved || (s.gain && slices.Contains(changed, service))
	}
	return improved
}

// HealthyRecheck allows a three-round check to keep an already verified
// configuration. It cannot establish a gain or justify switching profiles.
func HealthyRecheck(now, previous probe.Report, services []string) bool {
	if len(previous.Results) == 0 || !Complete(previous, services, previous.Results[0].Attempts) ||
		!Complete(now, services, 3) {
		return false
	}
	for _, service := range services {
		before, after := hosts(previous, service), hosts(now, service)
		if len(before) != len(after) {
			return false
		}
		for host, old := range before {
			cur, ok := after[host]
			// Complete accepts legacy rows. A quick check requires real
			// counters and every request must have succeeded in both runs.
			if !ok || old.attempts < 3 || cur.attempts != 3 || old.rate != 100 || cur.rate != 100 ||
				slowerResponses(old, cur) {
				return false
			}
		}
	}
	return true
}

type measurement struct {
	working, interrupted         bool
	attempts, rate, median, tail int // Successful requests in percent, times in ms.
}

// Complete distinguishes a finished run with no working hosts from an
// interrupted or malformed run. A shorter sample must not count as a win.
func Complete(r probe.Report, services []string, rounds int) bool {
	if len(services) == 0 || len(r.Results) == 0 || rounds < 1 || rounds > 5 {
		return false
	}
	if r.Results[0].Attempts == 0 {
		rounds = 0 // Legacy data must be consistent across the entire report.
	}
	for _, row := range r.Results {
		if !slices.Contains(services, row.Service) || row.Attempts != rounds {
			return false
		}
	}
	for _, id := range services {
		if len(hosts(r, id)) == 0 {
			return false
		}
	}
	return true
}

func hosts(r probe.Report, service string) map[string]measurement {
	if service == "" || r.Total != len(r.Results) {
		return nil
	}
	out := make(map[string]measurement)
	passed := 0
	for _, row := range r.Results {
		if row.OK {
			passed++
		}
		if row.Service != service {
			continue
		}
		if _, duplicate := out[row.Host]; duplicate || row.Host == "" {
			return nil
		}
		// A proxy exclusion or cancellation did not measure the route.
		// In particular, zero attempts here is not a legacy failed sample.
		if row.Problem == "proxy" || row.Problem == "cancelled" {
			return nil
		}
		// Reports produced before sample counts were added carry just OK.
		if row.Attempts == 0 && row.Successes == 0 {
			row.Attempts = 1
			if row.OK {
				row.Successes = 1
				if row.TailMs == 0 {
					row.TailMs = row.Ms
				}
			}
		}
		if row.Attempts < 1 || row.Attempts > 5 || row.Successes < 0 || row.Successes > row.Attempts ||
			row.OK != (row.Successes > row.Attempts/2) || (row.OK && row.Problem != "") || row.TailMs < 0 || row.Ms < 0 ||
			(row.Successes > 0) != (row.TailMs > 0) {
			return nil
		}
		if row.OK && (row.Ms == 0 || row.TailMs < row.Ms) {
			return nil
		}
		out[row.Host] = measurement{
			working: row.OK, interrupted: row.PolicyInterrupted,
			attempts: row.Attempts, rate: 100 * row.Successes / row.Attempts,
			median: row.Ms, tail: row.TailMs,
		}
	}
	if passed != r.Passed {
		return nil
	}
	return out
}

type score struct {
	endpoints                 map[string]measurement
	entryRate                 int
	index                     int
	gain                      bool
	working, success, minRate int
	worstTail, meanMedian     int
}

func slowerResponses(old, cur measurement) bool {
	if old.working && cur.median-old.median > max(40, old.median/5) {
		return true
	}
	// With a minority of successes, Ms can describe a failed attempt.
	// TailMs still describes the successes. Protect those when losses
	// are unchanged, but allow recovery from a few isolated replies.
	return old.tail > 0 && (old.working || cur.rate == old.rate) && cur.tail-old.tail > max(100, old.tail/4)
}

func assess(before, after map[string]measurement) (score, bool) {
	if len(before) == 0 || len(before) != len(after) {
		return score{}, false
	}
	s := score{minRate: 100}
	perfect := true
	oldTotal := 0
	for host, old := range before {
		cur, ok := after[host]
		if !ok || cur.attempts < old.attempts || cur.rate < old.rate {
			return score{}, false
		}
		if (old.working && !cur.working) || slowerResponses(old, cur) {
			return score{}, false
		}
		// A partial series interrupted by a sign-in, challenge or certificate
		// error is not evidence of network loss or a clean timing baseline.
		// Keep checking it for regressions and allow gains on other hosts.
		perfect = perfect && old.working && !old.interrupted && cur.rate == 100
		if !cur.working {
			continue
		}
		// At least 2/3 in screening or 4/5 in verification. A single
		// extra success out of five cannot by itself justify a change.
		// A second, reliable host cannot validate a 3/5 recovery here.
		if !old.working && cur.rate < 66 {
			return score{}, false
		}
		if cur.rate >= 66 && !old.interrupted && (!old.working || cur.rate-old.rate >= 25) {
			s.gain = true
		}
		s.working++
		s.success += cur.rate
		s.minRate = min(s.minRate, cur.rate)
		s.worstTail = max(s.worstTail, cur.tail)
		s.meanMedian += cur.median
		oldTotal += old.median
	}
	if s.working > 0 {
		// Faster responses alone count only on a completely reliable route.
		drop := oldTotal - s.meanMedian
		if perfect && drop >= 60*s.working && 4*drop >= oldTotal {
			s.gain = true
		}
		s.meanMedian /= s.working
	}
	return s, true
}

// Secondary endpoints cannot replace a missing homepage. Then consider
// coverage, total successes and the least reliable working endpoint.
func (s score) compareReliability(other score) int {
	if (s.entryRate > 0) != (other.entryRate > 0) {
		if s.entryRate > 0 {
			return 1
		}
		return -1
	}
	if s.working != other.working {
		return s.working - other.working
	}
	if s.success != other.success {
		return s.success - other.success
	}
	if s.minRate != other.minRate {
		return s.minRate - other.minRate
	}
	// Use homepage reliability as a tiebreaker before comparing timings.
	return s.entryRate - other.entryRate
}

// NoRegression applies the same per-host limits as profile selection. A DNS
// improvement can be useful outside HTTPS, so it need not also speed up HTTP.
func NoRegression(candidate, baseline probe.Report, services []string) bool {
	for _, service := range services {
		if _, ok := assess(hosts(baseline, service), hosts(candidate, service)); !ok {
			return false
		}
	}
	return len(services) > 0
}
