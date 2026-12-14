package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
)

// A DNS change for one application must not discard a confirmed recovery in
// another category. Discord and Telegram share a DNS rule, so even a faster
// Discord cannot justify the loss of Telegram on that same rule.
func TestAutomaticDNSAllServices(t *testing.T) {
	for _, scope := range []string{"windows", "browser"} {
		t.Run(scope, func(t *testing.T) {
			r := networkRequest(scope, "ai", "video", "chat", "dev", "games")
			r.Services = []string{"youtube", "discord", "chatgpt", "claude", "gemini", "studio", "perplexity", "telegram", "github", "gitlab", "npm", "pypi", "cursor", "copilot", "steam", "epic", "gog"}
			var live catalog.Plan
			var leases []catalog.Plan
			c, _ := setup(t, System{Supported: true, SelectDNS: dnsPlan, OptimizeDNS: networkPlan,
				EnableDNS: func(p catalog.Plan, target string) (func() error, error) {
					if target != scope || scope == "windows" && live != nil {
						t.Errorf("overlapping or incorrect lease: %v, %s", live, target)
					}
					if p["ai"].Provider != "google" {
						t.Errorf("changed manual DNS: %v", p)
					}
					live = p // Keep the published map to detect mutation during narrowing.
					leases = append(leases, p)
					return func() error { live = nil; return nil }, nil
				},
				Probe: func(_ context.Context, services []string, rounds int) probe.Report {
					if !slices.Equal(r.Services, services) {
						t.Error("must recheck every selected service")
					}
					video, chat := 0, 200
					if live["video"].Provider != "" {
						video = 130
					}
					if live["chat"].Provider != "" {
						chat = 80
					}
					report := paired(rounds, video, chat)
					thumb := report.Results[0]
					thumb.Host = "i.ytimg.com"
					report.Results = append(report.Results, thumb)
					if thumb.OK {
						report.Passed++
					}
					for _, id := range services[2:] {
						row := probe.Result{Service: id, Host: id + ".example.org", Attempts: rounds}
						if id != "telegram" || live["chat"].Provider == "" {
							row.OK, row.Ms, row.TailMs, row.Successes = true, 90, 120, rounds
							report.Passed++
						}
						report.Results = append(report.Results, row)
					}
					report.Total = len(report.Results)
					return report
				},
			})
			begin(t, c, dnsRequest(scope, "google"))
			want := maps.Clone(finish(t, c).DNS)
			begin(t, c, r)
			s := finish(t, c)
			if len(leases) != 3 || len(leases[1]) != 5 {
				t.Fatalf("expected initial, all, then narrowed DNS: %v, %s", leases, s.Message)
			}
			want["video"] = leases[1]["video"]
			if s.Error != "" || !slices.Equal(s.AutoDNS, []string{"video"}) || !maps.Equal(live, want) || !maps.Equal(s.DNS, want) ||
				s.Impact == nil || !s.Impact.DNSChanged || s.Impact.Restored != 2 || s.Impact.Lost != 0 {
				t.Fatalf("inconsistent result: DNS=%v auto=%v impact=%+v err=%q", s.DNS, s.AutoDNS, s.Impact, s.Error)
			}
		})
	}
}

// Exercise both an atomic browser replacement and the release/replace
// sequence on Windows, starting with an older, auto-managed chat rule.
func TestDNSSubsetRetry(t *testing.T) {
	for _, scope := range []string{"windows", "browser"} {
		cases := []string{"confirmed", "manual selection", "no gain", "lost gain", "other regression", "invalid probe", "cancel probe", "apply error"}
		if scope == "windows" {
			cases = append(cases, "cancel release", "failed release", "partial install")
		} else {
			cases = append(cases, "failed rollback")
		}
		for _, kind := range cases {
			t.Run(scope+"/"+kind, func(t *testing.T) {
				var c *Controller
				var live catalog.Plan
				var attempts, trialProbes int
				var retryCleanup bool
				warmup := true
				cancel := func() {
					if err := c.Start(Request{Action: "cancel"}); err != nil {
						t.Error(err)
					}
				}
				c, _ = setup(t, System{Supported: true,
					OptimizeDNS: func(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
						p, err := networkPlan(ctx, choices)
						if warmup {
							v := p["chat"]
							v.Provider = "google"
							p["chat"] = v
						}
						return p, err
					},
					EnableDNS: func(p catalog.Plan, _ string) (func() error, error) {
						if scope == "windows" && live != nil {
							t.Error("overlapping Windows leases")
						}
						if !warmup && p["video"].Provider != "" {
							attempts++
							if attempts == 2 {
								if p["chat"].Provider != "google" {
									t.Errorf("original provider missing: %v", p)
								}
								switch kind {
								case "apply error", "failed rollback":
									return nil, errors.New("replace failed")
								case "partial install":
									return nil, &DNSCleanupError{Err: errors.New("incomplete Windows cleanup"), Retry: func() error { retryCleanup = true; return nil }}
								}
							}
						} else if !warmup && (kind == "partial install" || kind == "failed rollback") {
							if kind == "partial install" {
								t.Error("restored before cleanup")
							}
							return nil, errors.New("restore failed")
						}
						live = p
						failed := false
						return func() error {
							if p["chat"].Provider == "cloudflare" && !failed {
								failed = true
								switch kind {
								case "cancel release":
									cancel()
								case "failed release":
									return errors.New("busy")
								}
							}
							live = nil
							return nil
						}, nil
					},
					Probe: func(_ context.Context, _ []string, n int) probe.Report {
						if live["video"].Provider == "" {
							return paired(n, 0, 180)
						}
						trialProbes++
						if trialProbes == 1 {
							if kind == "no gain" {
								return paired(n, 0, 0)
							}
							return paired(n, 110, 0)
						}
						if trialProbes == 2 {
							switch kind {
							case "lost gain":
								return paired(n, 0, 180)
							case "other regression":
								return paired(n, 110, 0)
							case "cancel probe":
								cancel()
							case "invalid probe":
								return probe.Report{}
							}
						}
						return paired(n, 110, 180)
					},
				})
				begin(t, c, networkRequest(scope, "chat"))
				previous := finish(t, c)
				if previous.Error != "" || previous.DNS["chat"].Provider != "google" {
					t.Fatal(previous)
				}
				warmup = false
				r := networkRequest(scope, "chat", "video")
				r.Full = true
				if kind == "manual selection" {
					r.DNS["video"] = "cloudflare"
				}
				begin(t, c, r)
				s := finish(t, c)
				if !maps.Equal(live, s.DNS) {
					t.Fatalf("unpublished lease change %v vs %v", live, s.DNS)
				}
				expected := 2
				switch kind {
				case "manual selection", "no gain", "cancel release", "failed release":
					expected = 1
				}
				if attempts != expected {
					t.Errorf("attempts=%d, want %d", attempts, expected)
				}
				wantError := kind == "invalid probe" || kind == "failed release" || kind == "failed rollback" || kind == "partial install"
				if (s.Error != "") != wantError {
					t.Errorf("error=%q", s.Error)
				}
				switch kind {
				case "confirmed":
					if !slices.Equal(s.AutoDNS, []string{"chat", "video"}) || live["chat"] != previous.DNS["chat"] || live["video"].Provider != "cloudflare" {
						t.Fatalf("previous rule lost: %v, %v", s.AutoDNS, live)
					}
				case "failed rollback", "partial install":
					if len(live) > 0 || len(s.AutoDNS) > 0 {
						t.Fatalf("rejected candidate left active: %v, %v", live, s.AutoDNS)
					}
					if kind == "partial install" {
						begin(t, c, request("stop"))
						if finish(t, c).Error != "" || !retryCleanup {
							t.Fatal("cleanup not retried")
						}
					}
				default:
					if !maps.Equal(live, previous.DNS) || !slices.Equal(s.AutoDNS, previous.AutoDNS) || s.Impact != nil {
						t.Fatalf("unexpected approval: %v, %v, %+v", live, s.AutoDNS, s.Impact)
					}
				}
			})
		}
	}
}

// Model cancellation immediately after the baseline probe's last check.
// The old Windows lease must not be released even briefly in that window.
type cancelAfterBaseline struct {
	context.Context
	cancel context.CancelFunc
}

func (ctx *cancelAfterBaseline) Err() error {
	err := ctx.Context.Err()
	if ctx.cancel != nil {
		ctx.cancel()
	}
	return err
}

func TestDNSCancelBeforeReplacement(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx := &cancelAfterBaseline{Context: parent}
	var starts, stops int
	c, _ := setup(t, System{Supported: true, SelectDNS: dnsPlan, OptimizeDNS: networkPlan,
		EnableDNS: func(catalog.Plan, string) (func() error, error) {
			starts++
			return func() error { stops++; return nil }, nil
		},
		Probe: func(_ context.Context, _ []string, n int) probe.Report {
			ctx.cancel = cancel
			return paired(n, 100, 100)
		},
	})
	begin(t, c, dnsRequest("windows", "google"))
	old := finish(t, c).DNS
	_, err := c.optimizeNetwork(ctx, networkRequest("windows", "video"), nil, &tuneTrial{})
	if !errors.Is(err, context.Canceled) || starts != 1 || stops != 0 || !maps.Equal(c.Snapshot().DNS, old) {
		t.Fatalf("lease changed after cancellation: starts=%d stops=%d err=%v", starts, stops, err)
	}
}

// A transient problem on an unchanged service should not cause a second
// lease replacement. Recheck all services once on the same connection.
func TestDNSSubsetRetryReusesLease(t *testing.T) {
	var activations, probes int
	c, _ := setup(t, System{Supported: true, OptimizeDNS: networkPlan,
		EnableDNS: func(catalog.Plan, string) (func() error, error) {
			activations++
			return func() error { return nil }, nil
		},
		Probe: func(_ context.Context, _ []string, n int) probe.Report {
			probes++
			switch probes {
			case 1:
				return paired(n, 0, 100)
			case 2:
				return paired(n, 100, 0)
			}
			return paired(n, 100, 100)
		},
	})
	begin(t, c, networkRequest("windows", "video"))
	s := finish(t, c)
	if s.Error != "" || activations != 1 || s.DNS["video"].Provider != "cloudflare" || s.Impact == nil || s.Impact.Lost != 0 {
		t.Fatalf("unconfirmed or replaced lease: %v %v %v", s.DNS, activations, s.Error)
	}
}
