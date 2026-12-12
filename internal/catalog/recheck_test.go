package catalog

import (
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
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
			wantSys, wantDoH := 1, len(providers)
			want := "quad9"
			switch mode {
			case "healthy":
				want = "google"
				wantDoH = 2
			case "manual":
				wantSys = 0
				wantDoH = 1
			case "primary lost", "backup lost":
				wantSys = 2
				wantDoH += 2
			}
			if err != nil || got["video"].Provider != want || int(sys.Load()) != wantSys*OptimizeTotal("video") || int(doh.Load()) != wantDoH*OptimizeTotal("video") {
				t.Fatalf("plan %v, error %v, calls system=%d, candidates=%d", got, err, sys.Load(), doh.Load())
			}
		})
	}
}
