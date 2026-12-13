package app

import (
	"context"
	"slices"
	"testing"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestQualityCheckFollowsLiveSelection(t *testing.T) {
	var seen []int
	var original []probe.Result
	c, engine := setup(t, System{Supported: true, Probe: func(_ context.Context, services []string, n int) probe.Report {
		seen = append(seen, n)
		rows := threeServices(n, 60, 120, 80).Results[4:]
		if n == 3 {
			if len(services) != 5 || slices.Contains(services, "ai") {
				t.Errorf("incomplete expansion: %v", services)
			}
			for i, r := range rows {
				rows[i].Service = profiles.Owner(r.Host)
			}
			rows = append(rows, probe.Result{Service: "chatgpt", Host: "api.openai.com", Kind: "tls", Attempts: 3, Problem: "timeout"})
			original = rows
		} else if !slices.Equal(services, []string{"ai"}) {
			t.Errorf("changed session: %v", services)
		}
		return probe.Report{Total: len(rows), Passed: 5, Results: rows, MedianMs: 80}
	}})
	start := request("start")
	start.Services = []string{"ai"}
	begin(t, c, start)
	if s := finish(t, c); s.Error != "" {
		t.Fatal(s.Error)
	}
	req := request("check")
	for _, full := range []bool{true, false} {
		req.Full = full
		begin(t, c, req)
		s := finish(t, c)
		if s.Error != "" || len(s.Measurements) != 1 || !slices.Equal(s.Tested, start.Services) || !slices.Equal(engine.launches, []string{"split"}) {
			t.Fatal(s)
		}
		report := s.Measurements[0]
		if (report.Total == 6) != full || report.Passed != 5 || report.Profile != "split" {
			t.Fatal(report)
		}
		for _, row := range report.Results {
			if row.Service != "ai" {
				t.Fatal(row)
			}
		}
	}
	if !slices.Equal(seen, []int{3, 1}) || original[5].Service != "chatgpt" {
		t.Fatal(seen, original)
	}
}

func TestQualityRejectsPartialResults(t *testing.T) {
	c, _ := setup(t, System{Probe: func(_ context.Context, _ []string, n int) probe.Report { return probe.Report{} }})
	req := request("check")
	req.Full = true
	begin(t, c, req)
	if s := finish(t, c); s.Error == "" || len(s.Measurements) > 0 {
		t.Fatal(s)
	}
}
