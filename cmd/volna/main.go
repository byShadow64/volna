// Command volna is the desktop client's private JSON Lines backend.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/byShadow64/volna/internal/app"
	"github.com/byShadow64/volna/internal/bundle"
	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/native"
	"github.com/byShadow64/volna/internal/panel"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/resolver"
	"github.com/byShadow64/volna/internal/runner"
	"github.com/byShadow64/volna/internal/strictjson"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		msg := err.Error()
		if os.Getenv("VOLNA_LANGUAGE") == "en" {
			msg = panel.English(msg)
		}
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(1)
	}
}

func run() error {
	// Reject interactive Windows launches before acquiring locks, handling
	// stale NRPT rules or touching the privileged engine location.
	if !redirected() {
		return errors.New("Откройте Волну через Volna.exe")
	}
	// The normal core accepts no arguments. Validate every other launch
	// before touching system state, including misspelled helper switches.
	if len(os.Args) > 1 {
		return runAI(os.Args[1:], os.Stdin, os.Stdout)
	}
	admin := runtime.GOOS == "windows" && runner.IsAdmin()
	var base string
	var err error
	var cleanupErr error
	if admin {
		release, err := lock()
		if err != nil {
			return err
		}
		defer release()
		cleanupErr = cleanupDNS()
		base, err = engineBase()
		if err != nil {
			return err
		}
	} else {
		base, err = os.UserConfigDir()
		if err != nil {
			return err
		}
		base = filepath.Join(base, "Volna")
	}
	engine := filepath.Join(base, "zapret2-"+bundle.Version)
	prefs := filepath.Join(base, "selection.json")
	nativeHub, err := native.Listen()
	if err != nil {
		return err
	}
	sys := app.System{
		Supported: admin, Recover: true,
		Memory:       &app.NetworkMemory{Path: filepath.Join(base, "networks.json"), Version: version + "/" + bundle.Version},
		SelectDNS:    catalog.Select,
		OptimizeDNS:  catalog.Optimize,
		PingDNS:      catalog.Ping,
		CheckDNSPort: dnsroute.CheckPort,
		EnableDNS:    func(p catalog.Plan, scope string) (func() error, error) { return enableDNS(nativeHub, admin, p, scope) },
		Proxy:        slices.ContainsFunc(probe.AllHosts(), resolver.UsesProxy),
		Preflight: func() error {
			if runtime.GOOS == "windows" {
				return checkConflict()
			}
			return nil
		},
		Remember: func(sel profiles.Selection) error { return save(prefs, sel) },
		Ready:    func() bool { return admin && bundle.Verify(engine) == nil },
		Probe: func(ctx context.Context, services []string, rounds int) probe.Report {
			if addr := nativeHub.Address(); addr != "" {
				routed := nativeHub.RoutedHosts()
				var direct []string
				for _, host := range (profiles.Selection{Services: services}).Domains() {
					if !slices.Contains(routed, host) {
						direct = append(direct, host)
					}
				}
				return probe.ViaExcept(ctx, services, rounds, addr, direct)
			}
			return probe.Run(ctx, services, rounds)
		},
		Install: func(ctx context.Context, progress func(string)) error {
			if !admin {
				return errors.New("Требуются права администратора")
			}
			// A stray ZIP next to an installed build must never override the
			// verified release payload or trigger network access.
			if bundle.Embedded {
				return bundle.Fetch(ctx, engine, progress)
			}
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			archive := offlineArchive(exe)
			if info, err := os.Lstat(archive); err == nil {
				if !info.Mode().IsRegular() {
					return errors.New("Ожидается файл ZIP без ссылок")
				}
				progress("Проверяем локальный архив zapret2…")
				return bundle.Import(archive, engine)
			} else if !os.IsNotExist(err) {
				return err
			}
			return bundle.Fetch(ctx, engine, progress)
		},
		Launch: func(ctx context.Context, sel profiles.Selection) (app.Process, error) {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if profiles.Native(sel.Profile) {
				return nativeHub.Start(sel)
			}
			if !admin {
				return nil, errors.New("Требуются права администратора")
			}
			args, err := sel.Args()
			if err != nil {
				return nil, err
			}
			var process *runner.Process
			err = runner.WithInitRetry(ctx, func() error {
				if err := checkConflict(); err != nil {
					return err
				}
				if err := bundle.Verify(engine); err != nil {
					return errors.New("Файлы движка изменены. Повторите установку")
				}
				var problem error
				process, problem = runner.Start(ctx, engine, args)
				return problem
			})
			if err != nil {
				return nil, err
			}
			return process, nil
		},
	}
	if cleanupErr != nil {
		sys.StartupError = cleanupErr.Error()
		sys.RetryDNSCleanup = cleanupDNS
	}
	core := panel.Panel{
		Controller: app.New(sys), Address: nativeHub.Address,
		Version: version, Initial: load(prefs, admin),
	}
	return core.Serve(os.Stdin, os.Stdout, nativeHub.Close)
}

// The distribution contains Volna.exe and app/Volna.Core.exe.
func offlineArchive(exe string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(exe)), "zapret2-"+bundle.Version+".zip")
}

func load(path string, admin bool) profiles.Selection {
	services := []string{"youtube", "discord"}
	initial := profiles.Selection{Profile: "local", Services: services}
	if admin {
		initial.Profile = "split"
	}
	entry, err := os.Lstat(path)
	if err != nil || !entry.Mode().IsRegular() || entry.Size() > strictjson.MaxBytes {
		return initial
	}
	f, err := os.Open(path)
	if err != nil {
		return initial
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > strictjson.MaxBytes || !os.SameFile(entry, info) {
		return initial
	}
	var s profiles.Selection
	raw, err := io.ReadAll(io.LimitReader(f, strictjson.MaxBytes+1))
	if err == nil && strictjson.Decode(raw, &s) && s.Validate() == nil && (admin || profiles.Native(s.Profile)) {
		return s
	}
	return initial
}

func save(path string, s profiles.Selection) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".selection-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := errors.Join(json.NewEncoder(tmp).Encode(s), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
