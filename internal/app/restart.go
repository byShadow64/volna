package app

import (
	"context"
	"errors"
	"maps"

	"github.com/byShadow64/volna/internal/profiles"
)

func sameSelection(a, b profiles.Selection) bool {
	return a.Profile == b.Profile && sameServices(a.Services, b.Services) && maps.Equal(a.Routes, b.Routes)
}

func (c *Controller) remember(sel profiles.Selection) bool {
	saved := c.sys.Remember == nil || c.sys.Remember(sel) == nil
	c.mu.Lock()
	c.savePending = !saved
	c.mu.Unlock()
	return saved
}

func processExit(p Process) error {
	if p != nil {
		select {
		case <-p.Done():
			if err := p.Err(); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	return errors.New("Движок завершил работу")
}

func (c *Controller) manualStart(ctx context.Context, wanted profiles.Selection, original *profiles.Selection) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c.mu.Lock()
	// A timed-out Stop may still be terminating the process. Retry that
	// cleanup before allowing any replacement, even for the same selection.
	keep := original != nil && !c.stopPending && sameSelection(*original, wanted) && processExit(c.proc) == nil
	retrySave := c.savePending
	if !keep {
		c.recent = nil // The process may have exited after Start checked it.
	}
	c.mu.Unlock()
	if keep {
		if !retrySave {
			return "", nil
		}
		wanted = *original
	} else {
		if err := c.stop(); err != nil {
			return "", err
		}
		err := c.start(ctx, wanted)
		if err == nil {
			c.mu.Lock()
			// Launch may have raced shutdown even when the process
			// survived the startup grace period. Do not persist it then.
			if err = ctx.Err(); err == nil {
				err = processExit(c.proc)
			}
			if err == nil {
				c.canRecover = true
			}
			c.mu.Unlock()
		}
		if err != nil {
			return "", errors.Join(err, c.restore(original))
		}
	}
	if !c.remember(wanted) {
		return "Профиль запущен, но сохранить выбор не удалось", nil
	}
	return "", nil
}
