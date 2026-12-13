package probe

import (
	"context"

	"github.com/byShadow64/volna/internal/profiles"
)

// QualityTargets reuses the service checks available in the survey. Expand
// the aggregate AI selection for this measurement only, so the public TLS
// checks are identical for the group and the five individual services.
func QualityTargets(ctx context.Context, services []string) (context.Context, []string) {
	ids := make([]string, 0, len(services))
	symptoms := make(map[string]string, len(services))
	for _, service := range services {
		if service != "ai" {
			ids = append(ids, service)
			symptoms[service] = "app"
			continue
		}
		for _, target := range targets {
			if target.service == "ai" {
				id := profiles.Owner(target.host)
				ids = append(ids, id)
				symptoms[id] = "app"
			}
		}
	}
	return WithSymptoms(ctx, symptoms), ids
}
