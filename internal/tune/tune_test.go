package tune

import (
	"testing"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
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
	services := []string{"youtube"}
	if !Complete(report(up), services, 3) || !Confirm(report(up), report(down), services) {
		t.Fatal("old rows without counters should still compare")
	}
	if Complete(report(up, row(image, 3, 3, 100, 150)), services, 3) {
		t.Fatal("legacy and counted samples cannot be mixed in one run")
	}
}

func TestSkippedOrCancelledMeasurementIsNotARecovery(t *testing.T) {
	services := []string{"youtube"}
	up := report(row(page, 3, 3, 120, 150))
	for _, invalid := range []probe.Result{
		{Host: page, Service: "youtube", Problem: "proxy"},
		{Host: page, Service: "youtube", Attempts: 3, Ms: 5, Problem: "cancelled"},
	} {
		base := report(invalid)
		if Complete(base, services, 3) || Confirm(up, base, services) ||
			Choose(base, []probe.Report{up}, "youtube") != -1 || NoRegression(up, base, services) {
			t.Errorf("a skipped or interrupted check justified a change: %+v", invalid)
		}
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

func TestChooseDoesNotAccumulateTailJitter(t *testing.T) {
	base := report(row(page, 0, 3, 4000, 0))
	stable := report(row(page, 3, 3, 300, 400))
	balanced := report(row(page, 3, 3, 220, 480))
	spiky := report(row(page, 3, 3, 100, 560))
	// Each adjacent tail differs by only 80 ms. Comparing the last
	// candidate only to its predecessor hides a 160 ms regression.
	for _, candidates := range [][]probe.Report{
		{stable, balanced, spiky}, {spiky, stable, balanced}, {balanced, spiky, stable},
		{stable, spiky, balanced}, {balanced, stable, spiky}, {spiky, balanced, stable},
	} {
		got := Choose(base, candidates, "youtube")
		if got < 0 || candidates[got].Results[0].TailMs != 480 {
			t.Errorf("wanted 480 ms tail in order %v, got index %d", candidates, got)
		}
	}
}

func TestChooseJitterThresholds(t *testing.T) {
	base := report(row(page, 0, 3, 4000, 0))
	full := func(ms, tail int) probe.Report { return report(row(page, 3, 3, ms, tail)) }
	for _, tc := range []struct {
		first, second probe.Report
		want          int
	}{
		{full(100, 1199), full(300, 1000), 0},
		{full(100, 1200), full(300, 1000), 1},
		{full(400, 500), full(361, 500), 0},
		{full(400, 500), full(360, 500), 1},
		{full(150, 200), full(126, 200), 0},
		{full(150, 200), full(125, 200), 1},
	} {
		if got := Choose(base, []probe.Report{tc.first, tc.second}, "youtube"); got != tc.want {
			t.Errorf("%v vs %v: got %d, want %d", tc.first, tc.second, got, tc.want)
		}
	}
}

func TestChooseProtectsWeakestHostAtEqualTotalLoss(t *testing.T) {
	base := report(row(page, 3, 5, 200, 250), row(image, 0, 5, 4000, 0))
	fast := report(row(page, 3, 5, 90, 120), row(image, 5, 5, 70, 120))
	balanced := report(row(page, 4, 5, 190, 220), row(image, 4, 5, 190, 220))
	if got := Choose(base, []probe.Report{fast, balanced}, "youtube"); got != 1 {
		t.Fatal("with eight successes each, avoid losing two out of five requests to one host")
	}
}

func TestPartialHostStillHasSuccessfulTimings(t *testing.T) {
	base := report(row(page, 2, 5, 4000, 150), row(image, 0, 5, 4000, 0))
	restored := row(image, 5, 5, 200, 250)
	services := []string{"youtube"}
	for _, tc := range []struct {
		name string
		page probe.Result
		want bool
	}{
		{"same losses and a spike", row(page, 2, 5, 4000, 251), false},
		{"fewer successes", row(page, 1, 5, 4000, 90), false},
		{"failure time is not a successful median", row(page, 2, 5, 4600, 250), true},
		{"recovered despite slower responses", row(page, 4, 5, 400, 510), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := report(restored, tc.page)
			if (Choose(base, []probe.Report{candidate}, "youtube") == 0) != tc.want ||
				Confirm(candidate, base, services) != tc.want || NoRegression(candidate, base, services) != tc.want {
				t.Fatalf("unexpected handling of partial host %+v", tc.page)
			}
		})
	}
}

func TestShortSampleCannotEraseLosses(t *testing.T) {
	services := []string{"youtube"}
	base := report(row(page, 3, 5, 400, 500))
	for _, n := range []int{1, 3, 4} {
		short := report(row(page, n, n, 100, 150))
		if Choose(base, []probe.Report{short}, "youtube") != -1 ||
			Confirm(short, base, services) || NoRegression(short, base, services) {
			t.Fatalf("accepted a shorter %d-request series against five attempts", n)
		}
	}
	longer := report(row(page, 5, 5, 100, 150))
	if !Confirm(longer, report(row(page, 2, 3, 400, 500)), services) {
		t.Fatal("a full fresh sample should still be able to confirm a gain")
	}
}

func TestConfirmChangedRequiresGainOnChangedRoute(t *testing.T) {
	base := report(row(page, 5, 5, 400, 500), row(chat, 5, 5, 120, 150))
	faster := row(page, 5, 5, 260, 440)
	jitter := report(faster, row(chat, 5, 5, 125, 160))
	services := []string{"youtube", "discord"}
	if ConfirmChanged(jitter, base, services, []string{"discord"}) ||
		!ConfirmChanged(jitter, base, services, []string{"youtube"}) {
		t.Fatal("a stable speedup should count only for the route that changed")
	}
	loss := report(faster, row(chat, 4, 5, 90, 120))
	if ConfirmChanged(loss, base, services, []string{"youtube"}) {
		t.Fatal("a loss on an unchanged service should veto the combined plan")
	}
}

func TestHealthyRecheckKeepsExistingConfigurationOnly(t *testing.T) {
	services := []string{"youtube", "discord"}
	now := report(row(chat, 3, 3, 140, 260), row(image, 3, 3, 600, 1250), row(page, 3, 3, 80, 120))
	for _, n := range []int{3, 5} {
		old := report(row(page, n, n, 400, 500), row(image, n, n, 500, 1000), row(chat, n, n, 100, 160))
		if !HealthyRecheck(now, old, services) {
			t.Fatalf("reordered hosts at permitted jitter thresholds with %d prior attempts", n)
		}
	}
	single := []string{"youtube"}
	old := report(row(page, 5, 5, 500, 710))
	faster := report(row(page, 3, 3, 100, 160))
	if !HealthyRecheck(faster, old, single) || Confirm(faster, old, single) ||
		NoRegression(faster, old, single) || Choose(old, []probe.Report{faster}, "youtube") != -1 {
		t.Fatal("only the quick recheck may accept three attempts against five")
	}
}

func TestHealthyRecheckRejectsLossAndIncompleteSamples(t *testing.T) {
	services := []string{"youtube"}
	ok := report(row(page, 3, 3, 200, 300))
	legacy := report(probe.Result{Host: page, Service: "youtube", OK: true, Ms: 120})
	for _, invalid := range []probe.Report{
		{}, legacy, report(row(page, 1, 1, 150, 210)), report(row(page, 2, 2, 150, 210)),
		report(row(page, 2, 3, 100, 160)), report(row(page, 4, 5, 100, 160)),
		report(row(image, 3, 3, 200, 300)), report(row(chat, 3, 3, 200, 300)),
		report(ok.Results[0], row(image, 3, 3, 200, 300)), report(ok.Results[0], ok.Results[0]),
		{Total: 1, Passed: 0, Results: ok.Results},
	} {
		if HealthyRecheck(ok, invalid, services) || HealthyRecheck(invalid, ok, services) {
			t.Fatalf("reused an invalid or mismatched sample %+v", invalid)
		}
	}
	for _, n := range []int{4, 5} {
		if HealthyRecheck(report(row(page, n, n, 150, 210)), ok, services) {
			t.Fatalf("expected exactly three attempts in a fresh recheck, got %d", n)
		}
	}
	if HealthyRecheck(ok, ok, nil) || HealthyRecheck(ok, ok, []string{"youtube", "discord"}) {
		t.Fatal("reused a report without the complete requested service set")
	}
}

func TestHealthyRecheckChecksEveryHost(t *testing.T) {
	base := report(row(page, 5, 5, 100, 160), row(image, 5, 5, 500, 1000), row(chat, 5, 5, 400, 500))
	for _, bad := range []probe.Result{
		row(page, 3, 3, 141, 160), row(page, 3, 3, 100, 261),
		row(image, 3, 3, 601, 1000), row(image, 3, 3, 500, 1251),
		row(chat, 2, 3, 90, 110),
	} {
		now := report(row(page, 3, 3, 70, 90), row(image, 3, 3, 100, 130), row(chat, 3, 3, 110, 150))
		for i, r := range now.Results {
			if r.Host == bad.Host {
				now.Results[i] = bad
			}
		}
		if HealthyRecheck(now, base, []string{"youtube", "discord"}) {
			t.Fatalf("a gain elsewhere masked a regression at %+v", bad)
		}
	}
}

func TestHomepageOutranksSecondaryAssets(t *testing.T) {
	const player = "www.youtube-nocookie.com"
	missing := func(name string) probe.Result { return row(name, 0, 3, 4000, 0) }
	ok := func(name string) probe.Result { return row(name, 3, 3, 50, 80) }
	base := report(missing(page), missing(image), missing(player))
	secondary := report(missing(page), ok(image), ok(player))
	entry := report(row(page, 3, 3, 270, 330), missing(image), missing(player))
	for _, list := range [][]probe.Report{{secondary, entry}, {entry, secondary}} {
		best := Choose(base, list, "youtube")
		if best < 0 || !EntryReached(list[best], "youtube") {
			t.Fatalf("selected only media assets with winner %d", best)
		}
	}
	// The priority cannot waive the no-regression rule.
	if Choose(secondary, []probe.Report{entry}, "youtube") != -1 {
		t.Fatal("discarded working endpoints")
	}
	if !EntryReached(report(ok(chat)), "discord") || EntryReached(entry, "telegram") {
		t.Fatal("unexpected entry point")
	}
}

func TestApplicationRoutesProtectHomepage(t *testing.T) {
	for _, tc := range []struct{ service, home, other string }{
		{"chatgpt", "chatgpt.com", "auth.openai.com"},
		{"claude", "claude.ai", "api.anthropic.com"},
		{"studio", "aistudio.google.com", "generativelanguage.googleapis.com"},
		{"perplexity", "www.perplexity.ai", "api.perplexity.ai"},
		{"github", "github.com", "api.github.com"},
		{"gitlab", "gitlab.com", "registry.gitlab.com"},
		{"pypi", "pypi.org", "files.pythonhosted.org"},
		{"cursor", "cursor.com", "api2.cursor.sh"},
		{"gog", "www.gog.com", "api.gog.com"},
		{"steam", "store.steampowered.com", "steamcommunity.com"},
	} {
		t.Run(tc.service, func(t *testing.T) {
			sample := func(pageReplies, otherReplies, ms int) probe.Report {
				page := row(tc.home, pageReplies, 3, ms, ms)
				other := row(tc.other, otherReplies, 3, ms, ms)
				page.Service, other.Service = tc.service, tc.service
				if pageReplies == 0 {
					page.TailMs = 0
				}
				if otherReplies == 0 {
					other.TailMs = 0
				}
				return report(page, other)
			}
			base, secondary, home := sample(0, 0, 4000), sample(0, 3, 40), sample(3, 0, 250)
			for _, list := range [][]probe.Report{{secondary, home}, {home, secondary}} {
				best := Choose(base, list, tc.service)
				if best < 0 || !list[best].Results[0].OK || !EntryReached(list[best], tc.service) {
					t.Fatalf("discarded working homepage, winner %d", best)
				}
			}
			if EntryReached(secondary, tc.service) || Choose(secondary, []probe.Report{home}, tc.service) != -1 {
				t.Fatal("lost an existing endpoint")
			}
			// At equal overall reliability, prefer a more consistent homepage.
			if Choose(base, []probe.Report{sample(2, 3, 40), sample(3, 2, 250)}, tc.service) != 1 {
				t.Fatal("chose an intermittent homepage for a faster secondary endpoint")
			}
		})
	}
}

func TestAIEntryForIndividualAndGroupedRoutes(t *testing.T) {
	for service, host := range map[string]string{
		"chatgpt": "chatgpt.com", "claude": "claude.ai", "gemini": "gemini.google.com",
		"studio": "aistudio.google.com", "perplexity": "www.perplexity.ai",
	} {
		for _, id := range []string{service, profiles.AIRoute(host)} {
			good := row(host, 3, 3, 90, 100)
			good.Service = id
			if !EntryReached(report(good), id) {
				t.Errorf("entry not recognized for %s / %s", id, host)
			}
		}
	}
}

func TestChooseDoesNotHideSpikesBehindAnotherHost(t *testing.T) {
	down := func(host string) probe.Result { return row(host, 0, 3, 4000, 0) }
	base := report(down(page), down(image))
	for _, tc := range []struct {
		name         string
		steady, fast int
		avoidFast    bool
	}{
		{"large spike", 250, 850, true},
		{"inside absolute margin", 250, 349, false},
		{"absolute boundary", 250, 350, true},
		{"inside relative margin", 700, 839, false},
		{"relative boundary", 700, 840, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, target := range []string{page, image} {
				other := page
				if target == page {
					other = image
				}
				// Both routes share an unrelated 1 s maximum. The lower
				// median on the target can hide a much worse slow response.
				common := row(other, 3, 3, 100, 1000)
				fast := report(row(target, 3, 3, 100, tc.fast), common)
				steady := report(common, row(target, 3, 3, 200, tc.steady))
				for _, set := range [][]probe.Report{{fast, steady}, {steady, fast}} {
					i := Choose(base, set, "youtube")
					if i < 0 || (hosts(set[i], "youtube")[target].tail == tc.fast) == tc.avoidFast {
						t.Errorf("%s: winner %d, avoid fast=%v", target, i, tc.avoidFast)
					}
				}
			}
		})
	}
}

func TestChooseBalancesConflictingHostTails(t *testing.T) {
	const player = "www.youtube-nocookie.com"
	base := report(row(page, 0, 3, 4000, 0), row(image, 0, 3, 4000, 0), row(player, 0, 3, 4000, 0))
	option := func(ms, first, second int) probe.Report {
		return report(row(page, 3, 3, ms, first), row(image, 3, 3, ms, second), row(player, 3, 3, ms, 1000))
	}
	a, b := option(75, 150, 800), option(130, 800, 150)
	// When each has a different spike there is no consistently steady
	// option, so retain the existing median comparison.
	if got := Choose(base, []probe.Report{b, a}, "youtube"); got != 1 {
		t.Fatalf("median fallback: %d", got)
	}
	steady := option(180, 240, 240)
	if got := Choose(base, []probe.Report{b, a, steady}, "youtube"); got != 2 {
		t.Fatalf("balanced route: %d", got)
	}
	// A loss on the steady option has higher priority than its timings.
	steady.Results[0].Successes = 2
	if got := Choose(base, []probe.Report{b, a, steady}, "youtube"); got != 1 {
		t.Fatalf("loss hidden by timings: %d", got)
	}
}

func TestInteractiveResponseIsNotARecoveredNetworkLoss(t *testing.T) {
	services := []string{"youtube"}
	interrupted := row(page, 2, 3, 400, 480)
	interrupted.PolicyInterrupted = true
	before := report(interrupted)
	for _, ms := range []int{400, 100} {
		candidate := report(row(page, 3, 3, ms, 480))
		if Choose(before, []probe.Report{candidate}, "youtube") != -1 || Confirm(candidate, before, services) {
			t.Errorf("a browser challenge alone justified switching profiles at %d ms", ms)
		}
		if !NoRegression(candidate, before, services) {
			t.Error("unchanged access counted as a regression")
		}
	}
	if NoRegression(report(row(page, 1, 3, 4000, 100)), before, services) {
		t.Fatal("regression hidden by a prior challenge")
	}
	// A real recovery on the other host still counts.
	withMissing := report(interrupted, row(image, 0, 3, 4000, 0))
	all := report(row(page, 3, 3, 400, 480), row(image, 3, 3, 110, 150))
	if !Confirm(all, withMissing, services) {
		t.Fatal("independent recovery lost")
	}
	interrupted.PolicyInterrupted = false
	if !Confirm(report(all.Results[0]), report(interrupted), services) {
		t.Fatal("genuine transport recovery lost")
	}
}

func TestChooseOnlyComparesEquivalentHostTails(t *testing.T) {
	const player = "www.youtube-nocookie.com"
	down := func(host string) probe.Result { return row(host, 0, 3, 4000, 0) }
	base := report(down(page), down(image), down(player))
	// The first candidate has a higher image tail but more replies there.
	// The other has the same overall coverage with different losses.
	fast := report(row(page, 3, 3, 80, 1000), row(image, 3, 3, 90, 850), row(player, 2, 3, 70, 200))
	other := report(row(page, 3, 3, 150, 1000), row(image, 2, 3, 130, 180), row(player, 3, 3, 160, 200))
	for _, missing := range []bool{false, true} {
		if missing {
			fast = report(fast.Results[0], fast.Results[1], down(player))
			other = report(other.Results[0], down(image), other.Results[2])
		}
		for _, set := range [][]probe.Report{{fast, other}, {other, fast}} {
			i := Choose(base, set, "youtube")
			if i < 0 || set[i].Results[0].Ms != 80 {
				t.Errorf("different loss counts or missing image: winner %d, missing=%v", i, missing)
			}
		}
	}
}
