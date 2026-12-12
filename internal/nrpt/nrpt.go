// Package nrpt installs temporary Windows DNS rules for selected zones only.
// Callers must hold Volna's system mutex and run the local DNS listener first.
package nrpt

import (
	"bufio"
	_ "embed"
	"errors"
	"io"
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
func Apply(domains []string) (func() error, error) {
	list, err := domainList(domains)
	if err != nil {
		return nil, err
	}
	return apply(list, command)
}

type factory func(string) (*exec.Cmd, error)

func apply(list string, build factory) (func() error, error) {
	cmd, err := build(list)
	if err != nil {
		return nil, err
	}
	release, err := run(cmd, true)
	if err != nil {
		if !errors.Is(err, errConflict) && !errors.Is(err, errIgnored) && cleanup(build) != nil {
			return nil, errors.Join(err, errCleanup)
		}
		return nil, err
	}
	// If PowerShell was interrupted before its finally block, retry with a
	// fresh guard. Report success only when it is safe to close the listener.
	return sync.OnceValue(func() error {
		if release() != nil && cleanup(build) != nil {
			return errCleanup
		}
		return nil
	}), nil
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
		case <-time.After(12 * time.Second):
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
	case <-time.After(18 * time.Second):
		return nil, errors.Join(errTimeout, stop())
	}
}
