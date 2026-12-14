package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

const tuneTimeout = 3 * time.Minute
const largeTuneExpired = "Проверка выбранных сервисов заняла слишком много времени. Повторите с меньшим набором."

// A large foreground search needs several waves of the same host checks.
// Give subsequent waves bounded extra time without increasing concurrency
// or prolonging a background repair during an active session.
func tuneBudget(r Request) time.Duration {
	if r.Repair {
		return tuneTimeout
	}
	extra := min(3, max(0, probe.Batches(r.Services, r.Symptoms)-1))
	return tuneTimeout + time.Duration(extra)*time.Minute
}

func validSymptoms(symptoms map[string]string, services []string) bool {
	for id, value := range symptoms {
		if !slices.Contains(services, id) {
			return false
		}
		switch value {
		case "auto", "website", "app", "video", "voice", "latency", "disconnect", "region":
		default:
			return false
		}
	}
	return true
}

func (c *Controller) endAutoLocked() {
	c.state.AutoManaged = false
	c.state.AutoServices = nil
	c.state.AutoScope = ""
	c.managed = Request{}
}

// A foreground choice defines the entire repair surface. No background
// message can enlarge it or re-enable a DNS category switched off manually.
func (c *Controller) prepareLocked(req *Request) error {
	if req.NetworkKey != "" && !validDigest(req.NetworkKey) {
		return errors.New("Неверный идентификатор сети")
	}
	if req.Repair {
		if req.Action != "tune" || !c.state.AutoManaged || c.stopPending ||
			!sameServices(c.state.AutoServices, req.Services) || profiles.Native(c.managed.Profile) != profiles.Native(req.Profile) {
			return errors.New("Автоматическое восстановление для этого профиля отключено")
		}
		// A pending Windows rollback invalidates the probe used to identify
		// failing routes. Never fall through to an unscoped background tune.
		if c.sys.RetryDNSCleanup != nil {
			return errors.New(dnsCleanupRequired)
		}
		// Even without a desktop hint, repair must not resume a cached
		// combination that would also change a healthy service.
		req.Full = true
		req.Selection = c.managed.Selection
		req.Symptoms = maps.Clone(c.managed.Symptoms)
		req.Scope, req.DNS = c.managed.Scope, maps.Clone(c.managed.DNS)
	}
	if !validSymptoms(req.Symptoms, req.Services) {
		return errors.New("Проверьте выбранные симптомы")
	}
	return nil
}

// Serialized worker. Auto preparation is allowed only with an elevated
// Windows core and no running engine. No automatic elevation occurs here.
func (c *Controller) runTune(ctx context.Context, r Request, original *profiles.Selection) (string, error) {
	if !profiles.Native(r.Profile) && !c.state.Ready {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		c.progress("Подготавливаем системный движок…")
		if err := c.sys.Install(ctx, c.progress); err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if !c.sys.Ready() {
			return "", errors.New("Сначала установите движок")
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	msg, err := c.autoTune(ctx, r, original)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil || c.closed || c.stopPending || (ctx.Err() != nil && c.state.Busy != "committing") {
		if c.stopPending || original != nil && c.state.Active == nil {
			c.endAutoLocked()
		}
		return msg, err
	}
	// A tune that had to restore a manually selected profile cannot silently
	// convert it to an automatic profile. A verified direct route may still
	// need repair later, even though no child engine is currently running.
	active := c.state.Active
	if active != nil && (c.state.Plan == nil && !c.state.AutoManaged || !sameServices(active.Services, r.Services) ||
		profiles.Native(active.Profile) != profiles.Native(r.Profile)) {
		return msg, nil
	}
	if active == nil && original == nil && len(c.state.AutoDNS) == 0 {
		if !slices.ContainsFunc(c.state.Measurements, func(sample Measurement) bool { return sample.Profile == Direct && sample.Passed > 0 }) {
			return msg, nil
		}
	}
	r.Symptoms = maps.Clone(r.Symptoms)
	r.DNS = maps.Clone(r.DNS)
	// Active manual rules stay pinned in state.DNS. A named provider that
	// failed or was rolled back must not be retried by a background repair.
	maps.DeleteFunc(r.DNS, func(_, choice string) bool { return choice != "auto" })
	if len(r.DNS) == 0 {
		r.Scope, r.DNS = "", nil
	}
	r.Services = slices.Clone(r.Services)
	c.managed = r
	c.state.AutoManaged = true
	c.state.AutoScope = "windows"
	if profiles.Native(r.Profile) {
		c.state.AutoScope = "browser"
	}
	c.state.AutoServices = r.Services
	return msg, nil
}

func (c *Controller) manualDNSLocked() {
	c.state.AutoDNS = nil
	c.managed.DNS = nil
	c.managed.Scope = ""
}
