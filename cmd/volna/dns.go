package main

import (
	"errors"
	"fmt"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/native"
	"github.com/byShadow64/volna/internal/nrpt"
	"github.com/byShadow64/volna/internal/resolver"
)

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
	dns, err := dnsroute.Listen(plan.Provider)
	if err != nil {
		return nil, fmt.Errorf("не удалось открыть локальный DNS на 127.0.0.1:53: %w", err)
	}
	undo, err := nrpt.Apply(plan.Domains())
	if err != nil {
		_ = dns.Close()
		return nil, err
	}
	return func() error {
		if err := undo(); err != nil {
			return err
		}
		return dns.Close()
	}, nil
}
