package main

import (
	"errors"
	"fmt"

	"github.com/byShadow64/volna/internal/app"
	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/native"
	"github.com/byShadow64/volna/internal/nrpt"
	"github.com/byShadow64/volna/internal/resolver"
)

// The caller holds the system mutex. Cleanup also acquires the guard's
// independent mutex, so a previous instance can finish releasing its lease.
func cleanupDNS() error {
	if err := nrpt.Cleanup(); err != nil {
		return fmt.Errorf("Не удалось проверить временные правила DNS Windows. %w", err)
	}
	return nil
}

func enableDNS(h *native.Hub, admin bool, plan catalog.Plan, scope string) (func() error, error) {
	if scope == "browser" {
		for _, host := range plan.Domains() {
			if resolver.UsesProxy(host) {
				return nil, errors.New("Переменная HTTPS_PROXY передаёт разрешение имён другому прокси. DNS в браузере для этих доменов недоступен")
			}
		}
		if err := h.SetDNS(plan); err != nil {
			return nil, err
		}
		return func() error { return h.SetDNS(nil) }, nil
	}
	if !admin || scope != "windows" {
		return nil, errors.New("Требуются права администратора Windows")
	}
	dns, err := dnsroute.Listen(plan.Route)
	if err != nil {
		return nil, err
	}
	undo, err := nrpt.Apply(plan.Domains(), dns.Addr())
	if err != nil {
		if !nrpt.IsCleanupError(err) {
			_ = dns.Close()
			return nil, err
		}
		// The guard exited but Windows may still point at this listener.
		// Keep it bound until our own remaining rules have been removed.
		undo = cleanupDNS
	}
	release := func() error {
		if err := undo(); err != nil {
			return err
		}
		return dns.Close()
	}
	if err != nil {
		return nil, &app.DNSCleanupError{Err: err, Retry: release}
	}
	return release, nil
}
