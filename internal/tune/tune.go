// Package tune chooses a measured profile for each service. Only the final
// joint measurement can confirm an improvement over the original setup.
package tune

import (
	"slices"

	"github.com/byShadow64/volna/internal/probe"
)

// Choose returns a candidate index, or -1 to keep the baseline. Reports may
// contain other services because each candidate is measured only once.
func Choose(baseline probe.Report, candidates []probe.Report, service string) int {
	before := hosts(baseline, service)
	choice := -1
	var best score
	for i, candidate := range candidates {
		s, safe := assess(before, hosts(candidate, service))
		if safe && s.gain && (choice == -1 || s.better(best)) {
			choice, best = i, s
		}
	}
	return choice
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

type measurement struct {
	working            bool
	rate, median, tail int // Successful requests in percent, times in ms.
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
		out[row.Host] = measurement{row.OK, 100 * row.Successes / row.Attempts, row.Ms, row.TailMs}
	}
	if passed != r.Passed {
		return nil
	}
	return out
}

type score struct {
	gain                                    bool
	working, success, worstTail, meanMedian int
}

func assess(before, after map[string]measurement) (score, bool) {
	if len(before) == 0 || len(before) != len(after) {
		return score{}, false
	}
	var s score
	perfect := true
	oldTotal := 0
	for host, old := range before {
		cur, ok := after[host]
		if !ok || cur.rate < old.rate {
			return score{}, false
		}
		if old.working && (!cur.working || cur.median-old.median > max(40, old.median/5) ||
			cur.tail-old.tail > max(100, old.tail/4)) {
			return score{}, false
		}
		perfect = perfect && old.working && cur.rate == 100
		if !cur.working {
			continue
		}
		// At least 2/3 in screening or 4/5 in verification. A single
		// extra success out of five cannot by itself justify a change.
		// A second, reliable host cannot validate a 3/5 recovery here.
		if !old.working && cur.rate < 66 {
			return score{}, false
		}
		if cur.rate >= 66 && (!old.working || cur.rate-old.rate >= 25) {
			s.gain = true
		}
		s.working++
		s.success += cur.rate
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

// Prefer coverage and reliability over latency. When both timings are within
// the jitter margins, retain the earlier candidate in the caller's order.
func (s score) better(other score) bool {
	if s.working != other.working {
		return s.working > other.working
	}
	if s.success != other.success {
		return s.success > other.success
	}
	slower, faster := max(s.worstTail, other.worstTail), min(s.worstTail, other.worstTail)
	if slower-faster >= max(100, faster/5) {
		return s.worstTail < other.worstTail
	}
	return other.meanMedian-s.meanMedian >= max(25, other.meanMedian/10)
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
