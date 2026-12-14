package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestTuneAllServices(t *testing.T) {
	// All 17 individually selectable applications. Both infrastructure
	// endpoints of the video and chat services must survive the final trial.
	services := []string{"youtube", "discord", "chatgpt", "claude", "gemini", "studio", "perplexity", "telegram", "github", "gitlab", "npm", "pypi", "cursor", "copilot", "steam", "epic", "gog"}
	for _, mode := range []string{"local", "split"} {
		for _, problem := range []string{"stable", "one bad candidate", "direct jitter", "persistent regression", "failed retry", "cancelled", "no confirmed gain", "lost background route"} {
			t.Run(mode+"/"+problem, func(t *testing.T) {
				r := rememberedRequest()
				r.Profile, r.Services = mode, services
				r.Symptoms = nil
				var e *engine
				var c *Controller
				var live profiles.Selection
				var saved []profiles.Selection
				var joint int
				other := profiles.For(mode)[1].ID
				c, e = setup(t, System{Supported: true, Remember: func(s profiles.Selection) error {
					saved = append(saved, s)
					return nil
				}, Probe: func(_ context.Context, selected []string, n int) probe.Report {
					if !slices.Equal(selected, services) {
						t.Errorf("incomplete joint evaluation: %v", selected)
					}
					active := current(e) != Direct
					combined := active && live.Generated()
					if combined {
						joint++
						if n != 5 {
							t.Errorf("joint rounds: %d", n)
						}
						if joint == 2 && problem == "cancelled" {
							if err := c.Start(Request{Action: "cancel"}); err != nil {
								t.Error(err)
							}
						}
					}
					var report probe.Report
					for _, id := range services {
						route := Direct
						if active {
							route = live.Route(id)
						}
						ms, issue := 100, ""
						switch id {
						case "youtube":
							if route != mode || combined && problem == "no confirmed gain" {
								ms, issue = 0, "timeout"
							}
						case "discord":
							// Always available. Its success cannot justify a change.
						case "claude":
							ms, issue = 0, "region"
						case "chatgpt":
							ms, issue = 0, "challenge"
						case "github":
							if combined && (problem == "persistent regression" || problem == "direct jitter" && joint == 1) {
								ms = 650
							}
							if combined && problem == "lost background route" {
								ms, issue = 0, "network"
							}
						case "steam":
							ms = 400
							if route == other {
								ms = 75
								if combined && problem != "stable" && problem != "direct jitter" && problem != "persistent regression" && problem != "lost background route" {
									ms, issue = 0, "network"
								}
							}
						}
						home := strings.TrimPrefix(profiles.Home(id), "https://")
						host, _, _ := strings.Cut(home, "/")
						hosts := []string{host}
						switch id {
						case "youtube":
							hosts = []string{"www.youtube.com", "i.ytimg.com"}
						case "discord":
							hosts = []string{"discord.com", "cdn.discordapp.com"}
						}
						for _, host := range hosts {
							row := probe.Result{Service: id, Host: host, Attempts: n, OK: ms > 0, Problem: issue}
							if row.OK {
								row.Successes, row.Ms, row.TailMs = n, ms, ms+5
								report.Passed++
							}
							report.Results = append(report.Results, row)
						}
					}
					report.Total = len(report.Results)
					return report
				}})
				e.onLaunch = func(_ context.Context, s profiles.Selection) error {
					live = s
					if s.Generated() && joint > 0 && problem == "failed retry" {
						return errors.New("cannot start reduced plan")
					}
					return s.Validate()
				}
				begin(t, c, r)
				s := finish(t, c)
				switch problem {
				case "stable", "one bad candidate", "direct jitter":
					if s.Error != "" || s.Active == nil || s.Plan == nil || len(saved) != 1 || s.Active.Route("youtube") != mode || s.Active.Route("discord") != Direct || s.Active.Route("claude") != Direct || s.Active.Route("chatgpt") != Direct {
						t.Fatalf("lost confirmed video recovery: %v, %v, attempts=%d, error=%q", s.Plan, s.Message, joint, s.Error)
					}
					if problem == "direct jitter" && len(e.launches) != len(profiles.For(mode))+1 {
						t.Fatalf("restarted a healthy profile: %v", e.launches)
					}
					if (joint == 1) != (problem == "stable") || joint > 2 {
						t.Fatalf("joint passes: %d", joint)
					}
					if (s.Active.Route("steam") == Direct) != (problem == "one bad candidate") {
						t.Fatalf("regressing route retained: %+v", s.Active)
					}
					if problem == "one bad candidate" && s.Reserves["steam"] == other {
						t.Fatal("failed trial advertised as a spare")
					}
					if s.Impact == nil || s.Impact.Restored != 2 || s.Impact.Lost != 0 {
						t.Fatalf("wrong comparison: %+v", s.Impact)
					}
				default:
					if s.Active != nil || s.Plan != nil || len(saved) > 0 || e.last.running() || (s.Error != "") != (problem == "failed retry") {
						t.Fatalf("unsafe partial commit: %v, attempts=%d, error=%q", s.Plan, joint, s.Error)
					}
					if joint > 2 || problem == "no confirmed gain" && joint != 1 || problem == "cancelled" && joint != 2 {
						t.Fatalf("joint passes: %d", joint)
					}
				}
			})
		}
	}
}

// A working YouTube thumbnail does not mean that the player or homepage
// recovered. A gain on Discord cannot authorize a failed YouTube route.
func TestTuneFailedServiceWithWorkingThumbnail(t *testing.T) {
	for _, issue := range []string{"spare succeeds", "spare fails", "policy", "no spare", "stop fails"} {
		t.Run(issue, func(t *testing.T) {
			r := rememberedRequest()
			var c *Controller
			var e *engine
			var live profiles.Selection
			var attempts int
			c, e = setup(t, System{Probe: func(_ context.Context, selected []string, n int) probe.Report {
				y, d := 0, 0
				problem := "timeout"
				if current(e) != Direct {
					if live.Route("discord") == "local" {
						d = 105
					}
					switch live.Route("youtube") {
					case "local":
						y = 100
					case "secure":
						if issue != "no spare" {
							y = 190
						}
					}
					if live.Generated() {
						attempts++
						if live.Route("youtube") == "local" || issue == "spare fails" {
							y = 0
						}
						switch issue {
						case "policy":
							problem = "region"
						case "stop fails":
							e.last.stopErr = errors.New("stop failed")
						}
					}
				}
				report := paired(n, y, d)
				if y == 0 {
					report.Results[0].Problem = problem
				}
				report.Results = append(report.Results, probe.Result{Service: "youtube", Host: "i.ytimg.com", Attempts: n, Successes: n, OK: true, Ms: 80, TailMs: 95})
				report.Total++
				report.Passed++
				return report
			}})
			e.onLaunch = func(_ context.Context, s profiles.Selection) error { live = s; return s.Validate() }
			begin(t, c, r)
			s := finish(t, c)
			if issue == "stop fails" {
				e.last.stopErr = nil
				if s.Error == "" || s.Plan != nil || s.Best != "" || attempts != 1 {
					t.Fatalf("continued without stopping the trial: %v, %v", attempts, s.Plan)
				}
				return
			}
			if s.Error != "" || attempts != 2 || s.ReserveUsed || s.Measurements[len(s.Measurements)-2].Profile != "verify-candidate" {
				t.Fatalf("unexpected number of attempts: %d, error %s", attempts, s.Error)
			}
			want := "secure"
			switch issue {
			case "spare fails":
				if s.Active != nil || s.Plan != nil || s.Best != "" {
					t.Fatalf("accepted failed recovery: %+v", s.Plan)
				}
				return
			case "no spare", "policy":
				want = Direct
			}
			if s.Plan == nil || s.Plan.Route("youtube") != want || s.Plan.Route("discord") != "local" || s.Reserves["youtube"] == "local" {
				t.Fatalf("wrong recovery decision: %+v (%v)", s.Plan, s.Reserves)
			}
		})
	}
}
