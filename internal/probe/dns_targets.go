package probe

import (
	"context"
	"maps"
	"slices"

	"github.com/byShadow64/volna/internal/profiles"
)

// DNSHosts returns only the built-in hosts for the selected services, in
// probe order. Neither a custom site nor a user-provided hostname may be sent
// to the list of DNS providers. For developer tools and game clients also
// include the registry or application endpoint for the default symptom.
// These checks are DNS-only, with no account or API request.
func DNSHosts(ctx context.Context, services []string) map[string][]string {
	symptoms, _ := ctx.Value(symptomsKey{}).(map[string]string)
	defaults := make(map[string]string, len(services))
	maps.Copy(defaults, symptoms)
	for _, service := range services {
		category := profiles.CategoryID(service)
		if (category == "dev" || category == "games") && (defaults[service] == "" || defaults[service] == "auto") {
			defaults[service] = "app"
		}
	}

	hosts := make(map[string][]string)
	for _, ep := range selectedTargets(context.WithValue(ctx, symptomsKey{}, defaults), services) {
		id := profiles.CategoryID(ep.service)
		if id == "" || profiles.CategoryID(profiles.Owner(ep.host)) != id || slices.Contains(hosts[id], ep.host) {
			continue
		}
		hosts[id] = append(hosts[id], ep.host)
	}
	return hosts
}
