package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/bundle"
	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/native"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/runner"
)

func TestElevatedDesktopLifecycle(t *testing.T) {
	// No NRPT rules or engine files are touched. Serve still starts a real
	// loopback hub, handles commands and owns the lock until final cleanup.
	for _, scenario := range []string{"locked", "invalid base", "stale and invalid", "clean", "retry", "pending"} {
		t.Run(scenario, func(t *testing.T) {
			var events []string
			locked, badBase, cleanup := errors.New("locked"), errors.New("base"), errors.New("stale rules")
			host := systemHost{
				lock: func() (func(), error) {
					events = append(events, "acquire")
					if scenario == "locked" {
						return nil, locked
					}
					return func() { events = append(events, "release") }, nil
				},
				cleanup: func() error {
					events = append(events, "cleanup")
					if scenario == "stale and invalid" || scenario == "pending" || scenario == "retry" && len(events) == 2 {
						return cleanup
					}
					return nil
				},
				base: func() (string, error) {
					events = append(events, "base")
					if scenario == "invalid base" || scenario == "stale and invalid" {
						return "", badBase
					}
					return t.TempDir(), nil
				},
				verify: bundle.Verify,
			}
			var out bytes.Buffer
			err := host.serve(strings.NewReader("{\"action\":\"state\"}\n{\"action\":\"quit\"}\n"), &out, true)
			want := "acquire cleanup base release"
			var problem error
			switch scenario {
			case "locked":
				want, problem = "acquire", locked
			case "stale and invalid":
				if !errors.Is(err, cleanup) {
					t.Errorf("startup error hid pending DNS cleanup: %v", err)
				}
				fallthrough
			case "invalid base":
				problem = badBase
			case "pending", "retry":
				want = "acquire cleanup base cleanup release"
				if scenario == "pending" {
					problem = cleanup
				}
			}
			if !errors.Is(err, problem) || strings.Join(events, " ") != want {
				t.Fatalf("got %v, %v; want %q, %v", events, err, want, problem)
			}
			if scenario == "invalid base" || scenario == "stale and invalid" || scenario == "locked" {
				if out.Len() != 0 {
					t.Fatal("served a request before acquiring system resources")
				}
				return
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			if len(lines) != 2 || !strings.Contains(lines[0], `"supported":true`) ||
				strings.Contains(lines[0], "stale rules") != (scenario != "clean") ||
				!strings.Contains(lines[1], `"quit":true`) || strings.Contains(lines[1], "stale rules") != (scenario == "pending") {
				t.Fatalf("wrong startup or shutdown status: %q", out.String())
			}
		})
	}
}

func TestBrowserServices(t *testing.T) {
	dir := t.TempDir()
	hub, err := native.Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	host := systemHost{conflict: func() error { return nil }}
	sys := host.system(dir, hub, false)
	if sys.Ready() || sys.Preflight() != nil || sys.Install(t.Context(), nil) == nil {
		t.Fatal("wrong standard user permissions")
	}
	if _, err := sys.EnableDNS(catalog.Plan{}, "windows"); err == nil {
		t.Fatal("global DNS allowed")
	}
	sel := profiles.Selection{Profile: "local", Services: []string{"discord"}}
	if err := sys.Remember(sel); err != nil {
		t.Fatal(err)
	}
	expectSelection(t, filepath.Join(dir, "selection.json"), false, "local", "discord")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if p, err := sys.Launch(ctx, sel); !errors.Is(err, context.Canceled) || p != nil {
		t.Fatal("cancelled launch accepted")
	}
	if _, err := sys.Launch(t.Context(), profiles.Selection{Profile: "split", Services: sel.Services}); err == nil {
		t.Fatal("engine allowed without privileges")
	}
	verifyCancelled := func() {
		if report := sys.Probe(ctx, []string{"youtube", "discord"}, 1); report.Total != 0 || len(report.Results) != 0 {
			t.Fatalf("published an interrupted probe: %+v", report)
		}
	}
	verifyCancelled()
	p, err := sys.Launch(t.Context(), sel)
	if err != nil || hub.Address() == "" {
		t.Fatal("failed to start browser", err)
	}
	verifyCancelled()
	if err := p.Stop(); err != nil || hub.Address() != "" {
		t.Fatal("failed to stop browser", err)
	}
}

func TestSystemLaunchOrder(t *testing.T) {
	dir := t.TempDir()
	expected := filepath.Join(dir, "zapret2-"+bundle.Version)
	sel := profiles.Selection{Profile: "split", Services: []string{"discord"}}
	args, err := sel.Args()
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"invalid", "conflict", "corrupt", "start failed", "ready"} {
		t.Run(scenario, func(t *testing.T) {
			var events []string
			process := new(runner.Process)
			host := systemHost{
				conflict: func() error {
					events = append(events, "conflict")
					if scenario == "conflict" {
						return errors.New("another process")
					}
					return nil
				},
				verify: func(dir string) error {
					events = append(events, "check")
					if dir != expected {
						t.Fatal(dir)
					}
					if scenario == "corrupt" {
						return bundle.Verify(dir)
					}
					return nil
				},
				start: func(_ context.Context, dir string, a []string) (*runner.Process, error) {
					events = append(events, "start")
					if dir != expected || !slices.Equal(args, a) {
						t.Fatalf("wrong launch parameters: %s %v", dir, a)
					}
					if scenario == "start failed" {
						return nil, errors.New("start failed")
					}
					return process, nil
				},
			}
			profile := sel
			want := "conflict check start"
			switch scenario {
			case "invalid":
				profile.Profile = "missing"
				want = ""
			case "conflict":
				want = "conflict"
			case "corrupt":
				want = "conflict check"
			}
			sys := host.system(dir, nil, true)
			p, err := sys.Launch(t.Context(), profile)
			if strings.Join(events, " ") != want || (scenario == "ready" && (err != nil || p != process)) || (scenario != "ready" && (err == nil || p != nil)) {
				t.Fatalf("launch %q: %v, %v, %v", scenario, events, p, err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := sys.Install(ctx, nil); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled install: %v", err)
			}
		})
	}
}

func TestDevelopmentArchive(t *testing.T) {
	base := t.TempDir()
	archive, engine := filepath.Join(base, "payload.zip"), filepath.Join(base, "engine")
	if err := installFromDisk(t.Context(), engine, base, nil); err == nil {
		t.Fatal("accepted directory as zip")
	}
	if err := os.WriteFile(archive, []byte("incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := installFromDisk(ctx, engine, archive, func(string) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Fatalf("read a cancelled archive: %v", err)
	}
	if err := installFromDisk(t.Context(), engine, archive, nil); err == nil {
		t.Fatal("accepted corrupt ZIP")
	}
	if _, err := os.Stat(engine); !os.IsNotExist(err) {
		t.Fatal("wrote an invalid engine")
	}
	// Invalid paths and a non-directory engine must fail before any download.
	if err := installFromDisk(t.Context(), engine, "bad\x00name", nil); err == nil {
		t.Fatal("invalid archive path")
	}
	if err := installFromDisk(t.Context(), archive, filepath.Join(base, "missing.zip"), nil); err == nil {
		t.Fatal("invalid engine path")
	}
}

func TestPlatformGuards(t *testing.T) {
	if runtime.GOOS == "windows" {
		return
	}
	if _, err := engineBase(); err == nil {
		t.Fatal("engine available")
	}
	if _, err := lock(); err == nil {
		t.Fatal("system mutex available")
	}
	if checkConflict() == nil || cleanupDNS() != nil {
		t.Fatal("unexpected platform checks")
	}
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	if err := (systemHost{}).serve(strings.NewReader(""), io.Discard, false); err == nil {
		t.Fatal("started without a user config directory")
	}
}
