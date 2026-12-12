package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
)

func dnsSystem(disable func() error) System {
	return System{
		Supported: true, SelectDNS: dnsPlan,
		EnableDNS: func(catalog.Plan, string) (func() error, error) { return disable, nil },
	}
}

func TestStopDNSWithoutProfile(t *testing.T) {
	for _, scope := range []string{"browser", "windows"} {
		t.Run(scope, func(t *testing.T) {
			disables := 0
			sys := dnsSystem(func() error { disables++; return nil })
			sys.Supported = scope == "windows"
			c, e := setup(t, sys)
			begin(t, c, dnsRequest(scope, "google"))
			if s := finish(t, c); s.Scope != scope {
				t.Fatal(s)
			}
			begin(t, c, Request{Action: "dns-test", DNS: map[string]string{"ai": "quad9"}})
			if s := finish(t, c); s.Preview == nil {
				t.Fatal(s)
			}
			for range 2 {
				begin(t, c, Request{Action: "stop"})
				s := finish(t, c)
				if s.Error != "" || s.Message == "" || s.DNS != nil || s.Scope != "" ||
					s.Active != nil || s.Preview != nil || len(e.launches) != 0 || disables != 1 {
					t.Fatalf("stop: %+v, disables=%d", s, disables)
				}
			}
		})
	}
}

func TestProfileSwitchesKeepDNS(t *testing.T) {
	disables := 0
	sys := dnsSystem(func() error { disables++; return nil })
	sys.Probe = func(context.Context, []string, int) probe.Report { return sample(120, 110) }
	c, _ := setup(t, sys)
	startOriginal(t, c)
	begin(t, c, dnsRequest("windows", "google"))
	finish(t, c)
	for _, action := range []string{"start", "compare", "tune"} {
		begin(t, c, request(action))
		s := finish(t, c)
		if s.Error != "" || s.Active == nil || s.Scope != "windows" || s.DNS["ai"].Provider != "google" || disables != 0 {
			t.Fatalf("%s changed DNS: %+v, disables=%d", action, s, disables)
		}
	}
}

func TestStopPartialFailureAndRetry(t *testing.T) {
	for _, tc := range []struct {
		name         string
		profile, dns bool
	}{
		{"profile", true, false},
		{"dns", false, true},
		{"both", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disables := 0
			c, e := setup(t, dnsSystem(func() error {
				disables++
				if tc.dns && disables == 1 {
					return errors.New("DNS failure")
				}
				return nil
			}))
			startOriginal(t, c)
			begin(t, c, dnsRequest("windows", "google"))
			finish(t, c)
			if tc.profile {
				e.last.stopErr = errors.New("profile failure")
			}
			begin(t, c, request("stop"))
			s := finish(t, c)
			e.last.stopErr = nil
			if s.Message != "" || strings.Contains(s.Error, "profile failure") != tc.profile ||
				strings.Contains(s.Error, "DNS failure") != tc.dns || e.last.running() != tc.profile ||
				(s.Active != nil) != tc.profile || (s.DNS != nil) != tc.dns || (s.Scope == "windows") != tc.dns || disables != 1 {
				t.Fatalf("wrong partial cleanup: %+v, attempts=%d", s, disables)
			}
			begin(t, c, request("stop"))
			s = finish(t, c)
			if s.Error != "" || s.Message == "" || s.DNS != nil || s.Scope != "" || s.Active != nil ||
				e.last.running() || (disables == 2) != tc.dns {
				t.Fatalf("retry: %+v, attempts=%d", s, disables)
			}
		})
	}
}

func TestStopAfterRecoveryLaunch(t *testing.T) {
	launched, release := make(chan struct{}), make(chan struct{})
	var block bool
	disables := 0
	sys := dnsSystem(func() error { disables++; return nil })
	sys.Recover = true
	sys.Ready = func() bool {
		if block {
			block = false
			close(launched)
			<-release
		}
		return true
	}
	c, e := setup(t, sys)
	startOriginal(t, c)
	begin(t, c, dnsRequest("windows", "quad9"))
	finish(t, c)
	block = true
	close(e.last.done)
	wait(t, launched)
	err := c.Start(request("stop"))
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	s := finish(t, c)
	if s.Active != nil || s.DNS != nil || s.Scope != "" || s.Error != "" || s.Message != stoppedMessage ||
		e.last.running() || disables != 1 || len(e.launches) != 2 {
		t.Fatalf("stop after launch: %+v, disables=%d", s, disables)
	}
}
