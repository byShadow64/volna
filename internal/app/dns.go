package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/byShadow64/volna/internal/catalog"
)

// DNSCleanupError means a failed Windows activation may have left rules
// behind. Retry owns the associated listener until cleanup succeeds.
type DNSCleanupError struct {
	Err   error
	Retry func() error
}

func (e *DNSCleanupError) Error() string { return e.Err.Error() }
func (e *DNSCleanupError) Unwrap() error { return e.Err }

func pingSummary(pings []catalog.Result) string {
	responded := 0
	for _, result := range pings {
		if result.Passed > 0 {
			responded++
		}
	}
	if responded == 0 {
		return "Ни один DNS-сервер не ответил"
	}
	return fmt.Sprintf("Получены ответы от %d из %d DNS-серверов", responded, len(pings))
}

// Enforce consent at the boundary as well as in the measurement scheduler.
// No extra category, substituted provider or implicit manual backup can
// change either the preview or an existing working configuration.
func (c *Controller) checkedDNS(ctx context.Context, choices map[string]string) (catalog.Plan, error) {
	plan, err := c.sys.SelectDNS(ctx, choices)
	if err != nil {
		return nil, err
	}
	if len(plan) == len(choices) && plan.Validate() == nil {
		for id, choice := range choices {
			if !plan[id].Matches(choice) {
				return nil, errors.New("Результат проверки DNS не соответствует вашему выбору.")
			}
		}
		return plan, nil
	}
	return nil, errors.New("Результат проверки DNS не соответствует вашему выбору.")
}

// All DNS changes run on the same serialized worker as profile changes.
// Never expose a half-tested plan or discard a working plan on lookup error.
func (c *Controller) configureDNS(ctx context.Context, r Request) error {
	c.progress("Проверяем DNS на адресах выбранных категорий…")
	plan, err := c.checkedDNS(ctx, r.DNS)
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
	// Browser plans are replaced atomically by Hub.SetDNS. An intermediate
	// empty plan would disconnect unchanged tunnels and drop their DNS caches.
	// On error applyDNS retains the previous plan and its disable callback.
	if scope == "browser" && r.Scope == "browser" {
		return c.applyDNS(plan, r.Scope)
	}
	if err = c.stopDNS(); err != nil {
		return err
	}
	err = c.applyDNS(plan, r.Scope)
	// Browser rules are independent, but never start a second Windows
	// lease while cleanup of the failed replacement is pending.
	if err != nil && len(old) > 0 && (scope != "windows" || c.sys.RetryDNSCleanup == nil) {
		if problem := c.applyDNS(old, scope); problem != nil {
			return errors.Join(err, fmt.Errorf("не удалось восстановить DNS: %w", problem))
		}
	}
	return err
}

func (c *Controller) applyDNS(plan catalog.Plan, scope string) error {
	off, err := c.sys.EnableDNS(plan, scope)
	if err != nil {
		var pending *DNSCleanupError
		if scope == "windows" && errors.As(err, &pending) {
			c.sys.RetryDNSCleanup = pending.Retry
		}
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

// Pending cleanup is independent of browser DNS. Never sweep stale rules
// while the current session owns a Windows lease, even if its undo fails.
func (c *Controller) releaseDNS() error {
	if c.state.Scope == "windows" {
		return c.stopDNS()
	}
	return errors.Join(c.stopDNS(), c.retryDNSCleanup())
}

func (c *Controller) retryDNSCleanup() error {
	if c.sys.RetryDNSCleanup == nil {
		return nil
	}
	if err := c.sys.RetryDNSCleanup(); err != nil {
		return err
	}
	c.sys.RetryDNSCleanup = nil
	return nil
}
