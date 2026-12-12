package app

import (
	"context"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestBoundedRecovery(t *testing.T) {
	saved := 0
	c, e := setup(t, System{Supported: true, Recover: true, Remember: func(s profiles.Selection) error {
		saved++
		if s.Profile != "reverse" {
			t.Errorf("saved %s", s.Profile)
		}
		return nil
	}})
	startOriginal(t, c)
	close(e.last.done)
	_ = c.Snapshot()
	deadline := time.Now().Add(4 * time.Second)
	for c.Snapshot().Busy != "" {
		if time.Now().After(deadline) {
			t.Fatal("recovery timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
	requireOriginal(t, c.Snapshot())
	if len(e.launches) != 2 || saved != 1 {
		t.Fatalf("launches=%v, saves=%d", e.launches, saved)
	}
	close(e.last.done)
	if s := c.Snapshot(); s.Active != nil || s.Busy != "" || s.Error == "" {
		t.Fatalf("expected no restart loop: %+v", s)
	}
}

func TestReferenceSeparateFromProfileMeasurements(t *testing.T) {
	c, _ := setup(t, System{Supported: true, Probe: func(ctx context.Context, services []string, rounds int) probe.Report {
		if rounds != 3 {
			t.Error("expected 3 attempts per target")
		}
		return sample(190, 350)
	}})
	begin(t, c, request("reference"))
	s := finish(t, c)
	if s.Reference == nil || s.Reference.MedianMs != 270 || len(s.Measurements) > 0 {
		t.Fatal(s)
	}
	startOriginal(t, c)
	if c.Start(request("reference")) == nil {
		t.Fatal("reference allowed with active engine")
	}
	begin(t, c, request("compare"))
	if s := finish(t, c); s.Reference == nil || s.Reference.MedianMs != 270 || len(s.Measurements) != 4 {
		t.Fatal(s)
	}
}
