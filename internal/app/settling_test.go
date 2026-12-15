package app

import (
	"context"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
)

func outageProbe(n int, reason string) probe.Report {
	report := paired(n, 0, 0)
	for i := range report.Results {
		report.Results[i].Problem = reason
	}
	return report
}

func TestWaitOnceForSharedNetworkFailures(t *testing.T) {
	for _, reason := range []string{"network", "timeout", "dns", "blocked", "region", "tls", "partial", "one service", "switch", "gap", "clock", "manual", "cancel", "success", "mixed"} {
		t.Run(reason, func(t *testing.T) {
			c := new(Controller)
			c.state.AutoManaged = true
			r := Request{Action: "check", Network: new(1)}
			now := time.Now()
			observe := func(report probe.Report, success bool) {
				c.state.Measurements = []Measurement{{Direct, report}}
				c.updateLatencyLocked(r, success, now)
				now = now.Add(15 * time.Second)
			}
			observe(outageProbe(1, "network"), true)
			if c.state.NetworkSettling {
				t.Fatal("skipped the first retry")
			}
			sample := outageProbe(1, "timeout")
			switch reason {
			case "manual":
				r.Network = nil
			case "gap":
				now = now.Add(slowWindow)
			case "clock":
				now = now.Add(-time.Minute)
			case "switch":
				r.Network = new(2)
			case "cancel":
			case "success":
				sample = paired(1, 110, 120)
			case "partial":
				sample = paired(1, 100, 0)
				sample.Results[1].Problem = "timeout"
			case "one service":
				sample.Results[0].Service = "discord"
			case "mixed":
				sample.Results[0].Problem = "network"
			default:
				sample = outageProbe(1, reason)
			}
			observe(sample, reason != "cancel")
			want := reason == "timeout" || reason == "network" || reason == "mixed"
			if c.state.NetworkSettling != want {
				t.Fatalf("shared outage: got %t want %t", c.state.NetworkSettling, want)
			}
			if want {
				observe(sample, true)
				if c.state.NetworkSettling || len(c.latency.confirmedFailures(r.Network, outageProbe(3, "network"), []string{"youtube", "discord"}, now)) != 2 {
					t.Fatal("permanent outage masked")
				}
			}
		})
	}
}

func TestDiagnosticDNSPreservesAutomaticHealthTimer(t *testing.T) {
	r := rememberedRequest()
	down := false
	c, _ := setup(t, System{Supported: true, Probe: func(_ context.Context, s []string, n int) probe.Report {
		if down {
			return outageProbe(n, "network")
		}
		return paired(n, 110, 130)
	}, PingDNS: func(context.Context) ([]catalog.Result, error) { return nil, nil },
		CheckDNSPort: func() (string, error) { return "127.0.0.1", nil },
		SelectDNS:    networkPlan, EnableDNS: func(catalog.Plan, string) (func() error, error) {
			t.Error("read-only diagnostic tried to change DNS")
			return nil, nil
		}})
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || !s.AutoManaged {
		t.Fatalf("initial setup: %q", s.Error)
	}
	down = true
	backgroundCheck(t, c, &r)
	at := c.latency.at
	for _, req := range []Request{{Action: "dns-port"}, {Action: "dns-test", DNS: map[string]string{"chat": "auto"}}, {Action: "dns-ping"}} {
		begin(t, c, req)
		if s := finish(t, c); s.Error != "" || c.latency.at != at {
			t.Fatalf("%s changed the last observation: %q", req.Action, s.Error)
		}
	}
	if s := backgroundCheck(t, c, &r); !s.NetworkSettling || s.Risk == nil {
		t.Fatal("diagnostics lost health evidence")
	}
	begin(t, c, Request{Action: "stop"})
	if s := finish(t, c); s.NetworkSettling || s.Risk != nil {
		t.Fatal("stop retained outage evidence")
	}
}
