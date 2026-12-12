// Command volna starts the local control panel and owns all running profiles.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/byShadow64/volna/internal/app"
	"github.com/byShadow64/volna/internal/browser"
	"github.com/byShadow64/volna/internal/bundle"
	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/native"
	"github.com/byShadow64/volna/internal/nrpt"
	"github.com/byShadow64/volna/internal/panel"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/resolver"
	"github.com/byShadow64/volna/internal/runner"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if runtime.GOOS == "windows" {
			fmt.Println("Нажмите Enter для выхода")
			fmt.Scanln()
		}
		os.Exit(1)
	}
}

func run() (resultErr error) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	admin := runtime.GOOS == "windows" && runner.IsAdmin()
	var base string
	var err error
	if admin {
		release, err := lock()
		if err != nil {
			return err
		}
		defer release()
		if err := nrpt.Cleanup(); err != nil {
			fmt.Fprintln(os.Stderr, "Проверка правил DNS:", err)
		}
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
	defer nativeHub.Close()
	sys := app.System{
		Supported: admin, Recover: true,
		SelectDNS: catalog.Select,
		EnableDNS: func(p catalog.Plan, scope string) (func() error, error) { return enableDNS(nativeHub, admin, p, scope) },
		Proxy:     resolver.UsesProxy("www.youtube.com") || resolver.UsesProxy("discord.com"),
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
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			archive := filepath.Join(filepath.Dir(exe), "zapret2-"+bundle.Version+".zip")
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
			if err := checkConflict(); err != nil {
				return nil, err
			}
			args, err := sel.Args()
			if err != nil {
				return nil, err
			}
			if err := bundle.Verify(engine); err != nil {
				return nil, errors.New("Файлы движка изменены. Повторите установку")
			}
			return runner.Start(ctx, engine, args)
		},
	}
	ctrl := app.New(sys)
	defer func() { resultErr = errors.Join(resultErr, ctrl.Close()) }()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	page := &panel.Panel{Controller: ctrl, Address: nativeHub.Address, Host: l.Addr().String(), Token: panel.Token(), Version: version, Initial: load(prefs, admin), Quit: cancel}
	server := http.Server{Handler: page, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	result := make(chan error, 1)
	go func() { result <- server.Serve(l) }()
	fmt.Printf("Волна %s\n\nЛичная ссылка на панель. Не передавайте её другим.\n%s\n\nНе закрывайте это окно во время работы. Для выхода нажмите Ctrl+C.\n", version, page.URL())
	if runtime.GOOS == "windows" {
		if err := browser.OpenPanel(page.URL()); err != nil {
			fmt.Println(err)
		}
	}
	select {
	case <-ctx.Done():
		shutdown, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		return server.Shutdown(shutdown)
	case err := <-result:
		return err
	}
}

func load(path string, admin bool) profiles.Selection {
	services := []string{"youtube", "discord"}
	initial := profiles.Selection{Profile: "local", Services: services}
	if admin {
		initial.Profile = "split"
	}
	f, err := os.Open(path)
	if err != nil {
		return initial
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return initial
	}
	var s profiles.Selection
	dec := json.NewDecoder(io.LimitReader(f, 1025))
	dec.DisallowUnknownFields()
	if dec.Decode(&s) == nil && dec.Decode(new(any)) == io.EOF && s.Validate() == nil && (admin || profiles.Native(s.Profile)) {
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
