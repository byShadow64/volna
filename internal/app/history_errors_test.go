package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestHistoryStorageFailuresPreservePriorFile(t *testing.T) {
	var disabled *NetworkMemory
	now := time.Now()
	if len(disabled.read(now).Entries) != 0 || disabled.forget() != nil {
		t.Fatal("disabled memory should be empty")
	}
	m, r := testMemory(t), rememberedRequest()
	if err := m.save(r, State{}, paired(3, 10, 20), now); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []networkRecord{
		{At: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Version: strings.Repeat("x", maxMemoryBytes+1)},
	} {
		if m.store(networkHistory{Entries: []networkRecord{bad}}) == nil || m.lookup(r, now) == nil {
			t.Fatal("failed write replaced history")
		}
	}
	dir := filepath.Dir(m.Path)
	if err := os.Chmod(m.Path, 0200); err == nil {
		if f, err := os.Open(m.Path); err == nil {
			f.Close()
		} else if m.lookup(r, now) != nil {
			t.Fatal("read an inaccessible entry")
		}
		if err := os.Chmod(m.Path, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dir, 0500); err == nil {
		if f, err := os.CreateTemp(dir, "probe-"); err == nil {
			f.Close()
			os.Remove(f.Name())
		} else if m.store(networkHistory{}) == nil {
			t.Fatal("write into a read-only directory")
		}
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if m.lookup(r, now) == nil || m.forget() != nil || m.forget() != nil {
		t.Fatal("history deletion was not idempotent")
	}
}

func TestInaccessibleHistoryDoesNotPreventTuning(t *testing.T) {
	m, r := testMemory(t), rememberedRequest()
	dir := filepath.Dir(m.Path)
	if err := os.WriteFile(dir, []byte("existing regular file"), 0600); err != nil {
		t.Fatal(err)
	}
	c, _ := setup(t, System{Memory: m, Probe: func(_ context.Context, _ []string, n int) probe.Report { return paired(n, 100, 100) }})
	begin(t, c, r)
	if s := finish(t, c); s.Error != "" || !s.AutoManaged || !strings.Contains(s.Message, "историю") {
		t.Fatalf("missing save warning: %+v", s)
	}
	begin(t, c, Request{Action: "forget-networks"})
	if s := finish(t, c); s.Error == "" || s.Message != "" || !s.AutoManaged {
		t.Fatalf("false success: %+v", s)
	}
	if b, err := os.ReadFile(dir); err != nil || string(b) != "existing regular file" {
		t.Fatalf("existing file modified: %s %v", b, err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), dir); err == nil && (m.store(networkHistory{}) == nil || m.forget() == nil) {
		t.Fatal("followed directory link")
	}
}

func TestHistoryResumeRejectsInvalidOrStaleEvidence(t *testing.T) {
	m, r := testMemory(t), rememberedRequest()
	now := time.Now()
	healthy := paired(3, 120, 110)
	if err := m.save(r, State{}, healthy, now); err != nil {
		t.Fatal(err)
	}
	c, e := setup(t, System{})
	for _, mode := range []string{"changed DNS", "invalid routing", "slow", "valid", "engine exit"} {
		t.Run(mode, func(t *testing.T) {
			rec := m.lookup(r, now)
			trial := &tuneTrial{memory: rec, direct: &healthy}
			switch mode {
			case "changed DNS":
				rec.DNS = catalog.Plan{"video": {Provider: "cloudflare"}}
			case "invalid routing":
				rec.Routes = []string{"invalid", "local"}
			case "slow":
				slow := paired(3, 1100, 110)
				trial.direct = &slow
			case "engine exit":
				if err := c.start(t.Context(), r.Selection); err != nil {
					t.Fatal(err)
				}
				close(e.last.done)
			}
			ok, _, err := c.resume(t.Context(), r.Selection, trial)
			if (err != nil) != (mode == "engine exit") || ok != (mode == "valid") || (trial.proven != nil) != ok {
				t.Fatalf("unexpected resume: %v, %v", ok, err)
			}
		})
	}
}

func TestHistoryResumeStopsOnProbeOrLaunchError(t *testing.T) {
	for _, stage := range []string{"baseline", "confirmation", "launch", "joint", "exit"} {
		t.Run(stage, func(t *testing.T) {
			m, r := testMemory(t), rememberedRequest()
			cached := profiles.Selection{Profile: profiles.SmartBrowser, Services: r.Services, Routes: map[string]string{"youtube": "local", "discord": Direct}}
			if err := m.save(r, State{Active: &cached}, paired(5, 100, 100), time.Now()); err != nil {
				t.Fatal(err)
			}
			var e *engine
			c, e := setup(t, System{Memory: m, Probe: func(_ context.Context, s []string, n int) probe.Report {
				if current(e) == Direct {
					if stage == "baseline" && n == 3 || stage == "confirmation" && n == 5 {
						return probe.Report{}
					}
					return paired(n, 600, 100)
				}
				if stage == "joint" {
					return probe.Report{}
				}
				if stage == "exit" {
					close(e.last.done)
				}
				return paired(n, 100, 100)
			}})
			if stage == "launch" {
				e.onLaunch = func(context.Context, profiles.Selection) error { return errors.New("engine failed") }
			}
			begin(t, c, r)
			if s := finish(t, c); s.Error == "" || s.Active != nil || s.AutoManaged || s.Plan != nil || s.MemoryHit || e.last.running() || len(e.launches) > 1 {
				t.Fatalf("unverified cached plan: %+v, launches %v", s, e.launches)
			}
		})
	}
}

func TestHistoryRejectsConcurrentReplacementAndFailedWrite(t *testing.T) {
	m, r := testMemory(t), rememberedRequest()
	now := time.Now()
	if err := m.save(r, State{}, paired(3, 10, 20), now); err != nil {
		t.Fatal(err)
	}
	prior, err := os.Lstat(m.Path)
	if err != nil {
		t.Fatal(err)
	}
	// Replace the file with a different valid snapshot after the metadata check.
	if err := m.save(r, State{}, paired(3, 100, 200), now); err != nil {
		t.Fatal(err)
	}
	if len(m.readVerified(prior).Entries) != 0 {
		t.Fatal("accepted file changed between inspection and open")
	}
	// Losing the write handle must discard just the temporary file.
	f, err := os.CreateTemp(filepath.Dir(m.Path), ".networks-*")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if err = m.replace(f, []byte("{}")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("missing write failure: %v", err)
	}
	if _, err = os.Stat(f.Name()); !os.IsNotExist(err) {
		t.Fatalf("left temporary file behind: %v", err)
	}
	if rec := m.lookup(r, now); rec == nil || rec.Timings[signature(r.NetworkKey, "youtube", "www.youtube.com")].Ms != 100 {
		t.Fatal("failed write discarded prior snapshot")
	}
}
