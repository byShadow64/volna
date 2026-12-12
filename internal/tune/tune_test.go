package tune

import (
	"testing"

	"github.com/byShadow64/volna/internal/probe"
)

const (
	page  = "www.youtube.com"
	image = "i.ytimg.com"
	chat  = "discord.com"
)

func row(host string, successes, attempts, ms, tail int) probe.Result {
	service := "youtube"
	if host == chat {
		service = "discord"
	}
	return probe.Result{Service: service, Host: host, OK: successes > attempts/2, Attempts: attempts,
		Successes: successes, Ms: ms, TailMs: tail}
}

func report(rows ...probe.Result) probe.Report {
	r := probe.Report{Total: len(rows), Results: rows}
	for _, h := range rows {
		if h.OK {
			r.Passed++
		}
	}
	return r
}

func TestIndependentSelectionAndJointConfirmation(t *testing.T) {
	down := row(page, 0, 3, 4000, 0)
	ok := row(chat, 3, 3, 400, 500)
	base := report(down, ok)
	candidates := []probe.Report{
		report(row(page, 3, 3, 200, 270), row(chat, 1, 3, 4000, 300)),
		report(row(chat, 3, 3, 250, 450), down),
	}
	if got := Choose(base, candidates, "youtube"); got != 0 {
		t.Errorf("youtube: got %d", got)
	}
	if got := Choose(base, candidates, "discord"); got != 1 {
		t.Errorf("discord: got %d", got)
	}
	if got := Choose(base, candidates, "absent"); got != -1 {
		t.Errorf("absent service: got %d", got)
	}

	services := []string{"youtube", "discord"}
	fresh := report(row(page, 0, 5, 4000, 0), row(chat, 5, 5, 400, 500))
	up := row(page, 4, 5, 230, 320)
	if Confirm(report(up, row(chat, 4, 5, 180, 300)), fresh, services) {
		t.Fatal("one partial failure erased by gain on another service")
	}
	if !Confirm(report(row(chat, 5, 5, 415, 510), up), fresh, services) {
		t.Fatal("genuine improvement rejected due to reordering or minor jitter")
	}
	if Confirm(report(up), fresh, services) || Confirm(report(up), fresh, nil) || Confirm(fresh, fresh, services) {
		t.Fatal("incomplete or unchanged measurement accepted")
	}
}

func TestChoosePrioritizesReliabilityThenLatency(t *testing.T) {
	missing := row(image, 0, 3, 4000, 0)
	base := report(row(page, 0, 3, 4000, 0), missing)
	one := report(row(page, 3, 3, 100, 150), missing)
	bothPartial := report(row(page, 2, 3, 120, 190), row(image, 2, 3, 150, 200))
	bothStable := report(row(page, 3, 3, 380, 550), row(image, 3, 3, 300, 450))
	badTail := report(row(page, 3, 3, 100, 850), row(image, 3, 3, 150, 200))
	fast := report(row(page, 3, 3, 120, 525), row(image, 3, 3, 190, 360))
	jitter := report(row(page, 3, 3, 110, 505), row(image, 3, 3, 180, 350))
	for _, tc := range []struct {
		name       string
		candidates []probe.Report
		want       int
	}{
		{"empty", nil, -1},
		{"unchanged", []probe.Report{base}, -1},
		{"more working hosts", []probe.Report{one, bothPartial}, 1},
		{"more reliable", []probe.Report{bothPartial, bothStable}, 1},
		{"avoid spikes", []probe.Report{badTail, bothStable}, 1},
		{"median with comparable tail", []probe.Report{bothStable, fast}, 1},
		{"stable order inside margin", []probe.Report{fast, jitter, fast}, 0},
		{"skip cancelled", []probe.Report{{}, one}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Choose(base, tc.candidates, "youtube"); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestRealGainThresholds(t *testing.T) {
	working := row(page, 5, 5, 400, 500)
	for _, tc := range []struct {
		name          string
		before, after probe.Result
		want          bool
	}{
		{"speed threshold", working, row(page, 5, 5, 300, 500), true},
		{"less than 25 percent", working, row(page, 5, 5, 301, 410), false},
		{"less than 60 ms", row(page, 5, 5, 150, 200), row(page, 5, 5, 91, 150), false},
		{"60 ms", row(page, 5, 5, 150, 200), row(page, 5, 5, 90, 150), true},
		{"tail spike despite speed", working, row(page, 5, 5, 220, 626), false},
		{"tail exactly at limit", working, row(page, 5, 5, 220, 625), true},
		{"faster with lost request", working, row(page, 4, 5, 120, 150), false},
		{"still unreliable", row(page, 4, 5, 400, 500), row(page, 4, 5, 120, 150), false},
		{"one extra response", row(page, 4, 5, 400, 500), working, false},
		{"stability gain", row(page, 3, 5, 400, 500), working, true},
		{"screening rescue", row(page, 0, 3, 4000, 0), row(page, 2, 3, 800, 900), true},
		{"unconfirmed rescue", row(page, 0, 5, 4000, 0), row(page, 3, 5, 800, 900), false},
		{"confirmed rescue", row(page, 0, 5, 4000, 0), row(page, 4, 5, 800, 900), true},
		{"ratio not raw count", row(page, 3, 3, 400, 500), row(page, 4, 5, 100, 140), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseline, candidate := report(tc.before), report(tc.after)
			if got := Confirm(candidate, baseline, []string{"youtube"}); got != tc.want {
				t.Errorf("Confirm: %v", got)
			}
			if got := Choose(baseline, []probe.Report{candidate}, "youtube"); (got == 0) != tc.want {
				t.Errorf("Choose: %d", got)
			}
		})
	}
}

func TestNoHostLeftBehind(t *testing.T) {
	base := report(row(page, 5, 5, 100, 160), row(image, 0, 5, 4000, 0))
	up := row(image, 5, 5, 220, 340)
	for _, bad := range []probe.Result{
		row(page, 0, 5, 4000, 0),
		row(page, 5, 5, 141, 200),
		row(page, 5, 5, 100, 261),
		row(page, 4, 5, 80, 120),
	} {
		if Confirm(report(bad, up), base, []string{"youtube"}) {
			t.Errorf("regression accepted: %+v", bad)
		}
	}
	if !Confirm(report(up, row(page, 5, 5, 140, 260)), base, []string{"youtube"}) {
		t.Fatal("boundary jitter was rejected")
	}
}

func TestIncompleteReports(t *testing.T) {
	base := report(row(page, 0, 3, 4000, 0))
	up := row(page, 3, 3, 100, 150)
	impossible := up
	impossible.OK = false
	for _, r := range []probe.Report{
		{}, report(up, up), report(row("", 3, 3, 100, 150)), report(row(image, 3, 3, 100, 150)),
		report(row(page, 4, 3, 100, 150)), report(row(page, 3, 3, 100, 99)), report(impossible),
		{Total: 2, Results: []probe.Result{up}},
	} {
		if Confirm(r, base, []string{"youtube"}) || Choose(base, []probe.Report{r}, "youtube") != -1 {
			t.Errorf("invalid report accepted: %+v", r)
		}
	}
}

func TestLegacyCounts(t *testing.T) {
	up := probe.Result{Host: page, Service: "youtube", OK: true, Ms: 120}
	down := probe.Result{Host: page, Service: "youtube", OK: false}
	if !Confirm(report(up), report(down), []string{"youtube"}) {
		t.Fatal("old rows without counters should still compare")
	}
}

func TestLiveReportCompleteness(t *testing.T) {
	full := row(page, 5, 5, 100, 120)
	short := row(page, 3, 3, 100, 120)
	badResponse := full
	badResponse.Problem = "content"
	services := []string{"youtube"}
	if !Complete(report(full), services, 5) || !Complete(report(row(page, 0, 5, 4000, 0)), services, 5) {
		t.Fatal("a completed test is valid even when every request failed")
	}
	for _, incomplete := range []probe.Report{
		{}, report(short), report(full, full), report(row(chat, 5, 5, 100, 120)), report(badResponse),
		report(full, probe.Result{Service: "youtube", Host: image, OK: true, Ms: 70}),
		report(row(page, 5, 5, 100, 0)), report(row(page, 0, 5, 4000, 5)),
		{Total: 1, Passed: 0, Results: []probe.Result{full}},
		{Total: 0, Passed: 1, Results: []probe.Result{full}},
	} {
		if Complete(incomplete, services, 5) {
			t.Errorf("accepted incomplete report: %+v", incomplete)
		}
	}
}

func TestRecoveryMustBeStableForEveryNewlyWorkingHost(t *testing.T) {
	base := report(row(page, 0, 5, 4000, 0), row(image, 0, 5, 4000, 0))
	for _, n := range []int{3, 4, 5} {
		candidate := report(row(page, n, 5, 210, 260), row(image, 5, 5, 150, 200))
		if Confirm(candidate, base, []string{"youtube"}) != (n >= 4) {
			t.Fatalf("incorrect verification with %d/5 and 5/5", n)
		}
	}
}
