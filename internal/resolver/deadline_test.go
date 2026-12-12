package resolver

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"
)

func TestRejectLookupAfterDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := withoutProxy()
		calls := 0
		r.lookup = func(ctx context.Context, host string) ([]netip.Addr, time.Duration, error) {
			calls++
			if calls == 1 {
				<-ctx.Done()
				return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, time.Minute, nil
			}
			return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, time.Minute, nil
		}
		if old, _, err := r.resolve(t.Context(), "discord.com", nil); !errors.Is(err, errDNS) || len(old.ips) > 0 {
			t.Errorf("late result accepted: %v %v", old, err)
		}
		answer, _, err := r.resolve(t.Context(), "discord.com", nil)
		if err != nil || calls != 2 || len(answer.ips) != 1 || answer.ips[0].String() != "1.1.1.1" {
			t.Errorf("late answer retained: %v %v (%d lookups)", answer, err, calls)
		}
	})
}
