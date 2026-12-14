package dnsroute

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"
)

// This is an opt-in availability report. It uses only IANA example names,
// the production POST client and its normal certificate checks. It cannot
// change any OS settings, enable profiles or use a user's list of sites.
func TestPublicDNS(t *testing.T) {
	if os.Getenv("VOLNA_LIVE_DOH") != "1" {
		t.Skip("set VOLNA_LIVE_DOH=1 to contact public DNS servers")
	}
	names := []string{"example.com", "example.org", "example.net"}
	ids := Providers()
	scores := make([]int, len(ids))
	slots := make(chan struct{}, 6)
	var group sync.WaitGroup
	for i, id := range ids {
		slots <- struct{}{}
		group.Go(func() {
			defer func() { <-slots }()
			for _, host := range names {
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
				ips, _, err := Lookup(ctx, id, host)
				if err == nil && ctx.Err() == nil && len(ips) > 0 {
					scores[i]++
				}
				cancel()
			}
		})
	}
	group.Wait()
	ok, full := 0, 0
	for i, id := range ids {
		t.Logf("public DNS %s %d/%d", id, scores[i], len(names))
		if scores[i] > 0 {
			ok++
		}
		if scores[i] == len(names) {
			full++
		}
	}
	t.Logf("received answers from %d/%d, complete %d", ok, len(ids), full)
	if full == 0 {
		t.Fatal("no resolver returned all three answers")
	}
}
