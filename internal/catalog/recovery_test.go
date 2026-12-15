package catalog

import (
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Four quick answers can hide two consistently late responses on the one
// site that prompted a DNS change. Exercise both fresh and remembered pairs.
func TestOptimizeRecoveryTargets(t *testing.T) {
	for _, tc := range []struct {
		name            string
		latency         [2]int
		primary, backup string
	}{
		{"persistent", [2]int{1400, 1300}, "cloudflare", "quad9"},
		{"one spike", [2]int{180, 8}, "google", "cloudflare"},
		{"below threshold", [2]int{67, 175}, "google", "cloudflare"},
		{"at threshold", [2]int{68, 175}, "cloudflare", "quad9"},
		{"remembered", [2]int{1400, 1300}, "cloudflare", "quad9"},
		{"both remembered slow", [2]int{1400, 1300}, "quad9", "google"},
		{"second round loss", [2]int{1400, 1300}, "cloudflare", "quad9"},
		{"only candidate", [2]int{1400, 1300}, "google", ""},
		{"unselected", [2]int{1400, 1300}, "google", "cloudflare"},
		{"system restored", [2]int{1400, 1300}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := WithServices(t.Context(), []string{"ai"})
				if tc.name == "remembered" || tc.name == "both remembered slow" {
					ctx = WithPreviousDNS(ctx, Plan{"ai": {Provider: "google", Backup: "cloudflare", Ms: 8}})
				}
				if tc.name == "unselected" {
					ctx = WithServices(t.Context(), []string{"claude", "gemini"})
				}
				var sys, google atomic.Int32
				os := func(_ context.Context, _, host string) ([]netip.Addr, error) {
					if host == "chatgpt.com." {
						n := sys.Add(1)
						if tc.name != "system restored" && (tc.name != "second round loss" || n == 2) {
							return nil, errors.New("no reply")
						}
					}
					return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
				}
				doh := func(_ context.Context, id, host string) (time.Duration, bool) {
					switch id {
					case "google":
						if host == "chatgpt.com" {
							attempt := (google.Add(1) - 1) % 2
							return time.Duration(tc.latency[attempt]) * time.Millisecond, true
						}
						return 8 * time.Millisecond, true
					case "cloudflare":
						if host == "chatgpt.com" && tc.name == "both remembered slow" {
							return 1500 * time.Millisecond, true
						}
						return 20 * time.Millisecond, tc.name != "only candidate"
					case "quad9":
						return 30 * time.Millisecond, tc.name != "only candidate"
					default:
						return 0, false
					}
				}
				got, err := optimizeWith(ctx, map[string]string{"ai": "auto"}, doh, os)
				result := got["ai"]
				if err != nil || result.Provider != tc.primary || result.Backup != tc.backup {
					t.Fatalf("got %+v (%v), want %q + %q", got, err, tc.primary, tc.backup)
				}
				if result.Provider == "google" && result.Ms != 8 {
					t.Fatal("the reported median must remain the observed value", result)
				}
				want := int32(2)
				switch tc.name {
				case "remembered", "both remembered slow":
					want = 4 // Both previous candidates and the full comparison.
				case "system restored":
					want = 1 // First successful baseline eliminated a possible gain.
				}
				if google.Load() != want {
					t.Fatalf("trials: %d want %d", google.Load(), want)
				}
			})
		})
	}
}
