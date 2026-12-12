package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/byShadow64/volna/internal/catalog"
)

// All DNS changes run on the same serialized worker as profile changes.
// Never expose a half-tested plan or discard a working plan on lookup error.
func (c *Controller) configureDNS(ctx context.Context, r Request) error {
	c.progress("Проверяем DNS на адресах выбранных категорий…")
	plan, err := c.sys.SelectDNS(ctx, r.DNS)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if ctx.Err() != nil {
		c.mu.Unlock()
		return ctx.Err()
	}
	old, scope := c.state.DNS, c.state.Scope
	c.state.Busy, c.state.Progress = "committing", "Применяем правила DNS…"
	c.mu.Unlock()
	if err = c.stopDNS(); err != nil {
		return err
	}
	if err = c.applyDNS(plan, r.Scope); err != nil && len(old) > 0 {
		if problem := c.applyDNS(old, scope); problem != nil {
			return errors.Join(err, fmt.Errorf("не удалось восстановить DNS: %w", problem))
		}
	}
	return err
}

func (c *Controller) applyDNS(plan catalog.Plan, scope string) error {
	off, err := c.sys.EnableDNS(plan, scope)
	if err != nil {
		return err
	}
	c.disableDNS = off
	c.update(func(s *State) {
		s.DNS, s.Scope = plan, scope
		s.clearResults()
	})
	return nil
}

func (c *Controller) stopDNS() error {
	if c.disableDNS != nil {
		if err := c.disableDNS(); err != nil {
			return err
		}
		c.disableDNS = nil
		c.update(func(s *State) {
			s.DNS, s.Scope = nil, ""
			s.clearResults()
		})
	}
	return nil
}
