package catalog

import (
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/dnsroute"
)

// Cache hits still use the same two independent rounds, including a
// comparison against the system resolver on every name.
func TestPreviousDNSRequiresLivePrimaryAndBackup(t *testing.T) {
	for _, mode := range []string{"healthy", "primary lost", "backup lost", "missing backup", "invalid", "manual"} {
		t.Run(mode, func(t *testing.T) {
			p := Result{Provider: "google", Backup: "cloudflare"}
			if mode == "missing backup" {
				p.Backup = ""
			}
			if mode == "invalid" {
				p.Backup = "unlisted"
			}
			ctx := WithPreviousDNS(t.Context(), Plan{"video": p})
			choice := "auto"
			if mode == "manual" {
				choice = "quad9"
			}
			var sys, doh atomic.Int32
			resolve := func(context.Context, string, string) ([]netip.Addr, error) {
				sys.Add(1)
				return nil, errors.New("system unavailable")
			}
			lookup := func(_ context.Context, id, host string) (time.Duration, bool) {
				doh.Add(1)
				switch id {
				case "google":
					return 15 * time.Millisecond, mode != "primary lost"
				case "cloudflare":
					return 22 * time.Millisecond, mode != "backup lost"
				case "quad9":
					return 9 * time.Millisecond, true
				}
				return 0, false
			}
			got, err := optimizeWith(ctx, map[string]string{"video": choice}, lookup, resolve)
			// One round per candidate, then confirm only those which passed.
			wantSys, wantRounds := 1, len(autoProviders)+3
			want := "quad9"
			switch mode {
			case "healthy":
				want = "google"
				wantRounds = 4
			case "manual":
				wantSys = 0
				wantRounds = 2
			case "primary lost", "backup lost":
				wantSys = 2
				wantRounds = 3 + len(autoProviders) + 2
			}
			if err != nil || got["video"].Provider != want || int(sys.Load()) != wantSys*OptimizeTotal(t.Context(), "video") || int(doh.Load()) != wantRounds*sampleCount("video") {
				t.Fatalf("plan %v, error %v, calls system=%d, candidates=%d", got, err, sys.Load(), doh.Load())
			}
		})
	}
}

// A previous manual choice, including one in a mixed plan, must never be
// reused as an automatic primary or fallback. Check both selection paths.
func TestManualProvidersStayOptIn(t *testing.T) {
	manual := 0
	for _, id := range dnsroute.Providers() {
		if dnsroute.Automatic(id) {
			continue
		}
		manual++
		t.Run(id, func(t *testing.T) {
			for _, invalid := range []Plan{
				{"video": {Provider: id, Backup: "google"}},
				{"video": {Provider: "google", Backup: id}},
			} {
				if invalid.Validate() == nil || len(invalid.Domains()) != 0 ||
					invalid.Route("www.youtube.com") != (dnsroute.Route{}) ||
					len(priorDNS(WithPreviousDNS(t.Context(), invalid))) != 0 {
					t.Fatalf("accepted manual provider in pair %v", invalid)
				}
			}
			prior := Plan{
				"video": {Provider: id},
				"chat":  {Provider: "google", Backup: "cloudflare"},
			}
			ctx := WithPreviousDNS(t.Context(), prior)
			if hints := priorDNS(ctx); len(hints) != 1 || hints["chat"] != prior["chat"] || len(prior) != 2 {
				t.Fatalf("unexpected hints %v or mutated original plan %v", hints, prior)
			}
			choices := map[string]string{"video": "auto", "dev": id}
			var submitted atomic.Int32
			doh := func(_ context.Context, provider, name string) (time.Duration, bool) {
				if name == "github.com" || name == "gitlab.com" {
					submitted.Add(1)
					if provider != id {
						t.Errorf("manual query %s sent to %s", name, provider)
					}
				} else if !dnsroute.Automatic(provider) {
					t.Errorf("automatic query %s sent to %s", name, provider)
				}
				return time.Millisecond, true
			}
			verify := func(plan Plan, err error) {
				if err != nil || len(plan) != len(choices) || plan.Validate() != nil ||
					plan["dev"].Provider != id || plan["dev"].Backup != "" ||
					!dnsroute.Automatic(plan["video"].Provider) || !dnsroute.Automatic(plan["video"].Backup) {
					t.Fatal(plan, err)
				}
			}
			verify(selectWith(ctx, choices, doh))
			verify(optimizeWith(ctx, choices, doh, func(_ context.Context, _, host string) ([]netip.Addr, error) {
				if host != "www.youtube.com." && host != "i.ytimg.com." {
					t.Errorf("manual query %s sent to the system resolver", host)
				}
				return nil, errors.New("offline")
			}))
			if submitted.Load() != 3*int32(sampleCount("dev")) {
				t.Fatalf("manual query count %d", submitted.Load())
			}
		})
	}
	if manual == 0 {
		t.Fatal("expected at least one manual provider")
	}
}

func TestMatchesUserChoice(t *testing.T) {
	for _, id := range dnsroute.Providers() {
		single := Result{Provider: id}
		pair := Result{Provider: id, Backup: "google"}
		if !single.Matches(id) || single.Matches("auto") != dnsroute.Automatic(id) ||
			single.Matches("other") || pair.Matches(id) ||
			pair.Matches("auto") != (dnsroute.Automatic(id) && id != pair.Backup) {
			t.Errorf("incorrect manual/automatic validation for %s", id)
		}
	}
	for _, id := range []string{"", "auto", "other"} {
		r := Result{Provider: id}
		if r.Matches(id) || r.Matches("auto") {
			t.Errorf("accepted an unresolved provider %q", id)
		}
	}
}
