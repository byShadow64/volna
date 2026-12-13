// Package nrpt installs temporary Windows DNS rules for selected zones only.
// Callers must hold Volna's system mutex and run the local DNS listener first.
package nrpt

import (
	"bufio"
	_ "embed"
	"errors"
	"io"
	"net/netip"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/byShadow64/volna/internal/netguard"
)

//go:embed guard.ps1
var guardScript string

var (
	errConflict = errors.New("Обнаружен конфликт с действующими правилами DNS или запущена другая копия Волны")
	errIgnored  = errors.New("Windows не применила локальные правила DNS. Проверьте групповые политики")
	errCleanup  = errors.New("Не удалось подтвердить удаление временных правил DNS. Повторно запустите Волну от имени администратора")
	errTimeout  = errors.New("Windows не ответила вовремя при настройке DNS")
	errGuard    = errors.New("Не удалось настроить правила DNS. Проверьте права администратора и доступность модуля DnsClient в Windows PowerShell")
)

func domainList(domains []string) (string, error) {
	if len(domains) == 0 || len(domains) > 256 {
		return "", errors.New("Выберите от 1 до 256 доменов для DNS")
	}
	zones := make([]string, len(domains))
	for i, d := range domains {
		if !netguard.ValidName(d) {
			return "", errors.New("Недопустимый домен для правила DNS")
		}
		zones[i] = strings.ToLower(d)
	}
	slices.Sort(zones)
	list := strings.Join(slices.Compact(zones), ",")
	if len(list) > 8000 {
		return "", errors.New("Список доменов для DNS слишком длинный")
	}
	return list, nil
}

// Apply returns an idempotent rollback function. Call it before closing DNS.
func Apply(domains []string, server netip.AddrPort) (func() error, error) {
	list, err := domainList(domains)
	if err != nil {
		return nil, err
	}
	return apply(list, server, command)
}

type factory func(string) (*exec.Cmd, error)

func apply(list string, server netip.AddrPort, build factory) (func() error, error) {
	switch server.String() {
	case "127.0.0.1:53", "127.0.0.2:53", "127.0.0.3:53", "127.0.0.4:53", "[::1]:53":
	default:
		return nil, errGuard
	}
	cmd, err := build(list)
	if err != nil {
		return nil, err
	}
	cmd.Env = append(cmd.Env, "VOLNA_NRPT_SERVER="+server.Addr().String())
	release, err := run(cmd, true)
	if err != nil {
		if errors.Is(err, errConflict) || errors.Is(err, errIgnored) {
			return nil, err
		}
		// Code 4 describes the original guard's cleanup. The activation
		// failed, but only the retry decides whether to keep DNS open.
		if IsCleanupError(err) {
			err = errGuard
		}
		if cleanup(build) != nil {
			return nil, errors.Join(err, errCleanup)
		}
		return nil, err
	}
	return rollback(release, func() error { return cleanup(build) }), nil
}

// Stop the original guard once. If it was interrupted before its finally
// block, allow subsequent calls to retry cleanup until it succeeds.
func rollback(release, retry func() error) func() error {
	var mu sync.Mutex
	var done bool
	return func() error {
		mu.Lock()
		defer mu.Unlock()
		if release != nil {
			done = release() == nil
			release = nil
		}
		if !done {
			if retry() != nil {
				return errCleanup
			}
			done = true
		}
		return nil
	}
}

func cleanup(build factory) error {
	cmd, err := build("")
	if err != nil {
		return err
	}
	_, err = run(cmd, false)
	return err
}

func exitError(err error) error {
	if err == nil {
		return nil
	}
	var e *exec.ExitError
	if errors.As(err, &e) {
		switch e.ExitCode() {
		case 2:
			return errConflict
		case 3:
			return errIgnored
		case 4:
			return errCleanup
		}
	}
	return errGuard
}

func run(cmd *exec.Cmd, apply bool) (func() error, error) {
	return runWithTimeouts(cmd, apply, 18*time.Second, 12*time.Second)
}

func runWithTimeouts(cmd *exec.Cmd, apply bool, startup, shutdown time.Duration) (func() error, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, errGuard
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, errGuard
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, errGuard
	}
	ready := make(chan struct{})
	done := make(chan struct{})
	var result error
	go func() {
		reader := bufio.NewScanner(out)
		for reader.Scan() {
			if strings.TrimSpace(reader.Text()) == "VOLNA_READY" {
				close(ready)
				break
			}
		}
		io.Copy(io.Discard, out)
		result = exitError(cmd.Wait())
		close(done)
	}()
	stop := func() error {
		in.Close()
		select {
		case <-done:
			return result
		case <-time.After(shutdown):
			// This is our private helper, never an existing PowerShell process.
			_ = cmd.Process.Kill()
			out.Close()
			return errTimeout
		}
	}
	if !apply {
		return nil, stop()
	}
	select {
	case <-ready:
		return stop, nil
	case <-done:
		if result == nil {
			return nil, errGuard
		}
		return nil, result
	case <-time.After(startup):
		return nil, errors.Join(errTimeout, stop())
	}
}
