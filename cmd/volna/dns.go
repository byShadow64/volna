package main

import (
	"errors"
	"fmt"
	"io"
	"net/netip"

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
		return browserDNS(h, plan, resolver.UsesProxy)
	}
	if !admin || scope != "windows" {
		return nil, errors.New("Требуются права администратора Windows")
	}
	guard := ruleGuard{
		domains: plan.Domains(), apply: nrpt.Apply,
		pending: nrpt.IsCleanupError, cleanup: cleanupDNS,
	}
	return guard.bind(dnsroute.Listen(plan.Route))
}

func browserDNS(h *native.Hub, plan catalog.Plan, usesProxy func(string) bool) (func() error, error) {
	for _, host := range plan.Domains() {
		if usesProxy(host) {
			return nil, errors.New("Переменная HTTPS_PROXY передаёт разрешение имён другому прокси. DNS в браузере для этих доменов недоступен")
		}
	}
	if err := h.SetDNS(plan); err != nil {
		return nil, err
	}
	return func() error { return h.SetDNS(nil) }, nil
}

type dnsListener interface {
	io.Closer
	Addr() netip.AddrPort
}

type ruleGuard struct {
	domains []string
	apply   func([]string, netip.AddrPort) (func() error, error)
	pending func(error) bool
	cleanup func() error
}

// Accept the pair returned by dnsroute.Listen. The listener must outlive
// the DNS rules, even across a failed activation.
func (g ruleGuard) bind(dns dnsListener, listenErr error) (func() error, error) {
	if listenErr != nil {
		return nil, listenErr
	}
	undo, err := g.apply(g.domains, dns.Addr())
	if err != nil {
		if !g.pending(err) {
			return nil, errors.Join(err, dns.Close())
		}
		// The guard exited but Windows may still point at this listener.
		// Keep it bound until our own remaining rules have been removed.
		undo = g.cleanup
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
