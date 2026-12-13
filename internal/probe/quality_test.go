package probe

import (
	"slices"
	"testing"

	"github.com/byShadow64/volna/internal/profiles"
)

func TestQualityTargets(t *testing.T) {
	services := []string{"youtube", "discord", "ai", "cursor", "site:example.org"}
	request := slices.Clone(services)
	initial := WithSymptoms(t.Context(), map[string]string{"discord": "website"})
	ctx, ids := QualityTargets(initial, services)
	if err := profiles.ValidateServices(ids); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(services, request) || len(selectedTargets(initial, []string{"discord"})) != 2 {
		t.Fatal("detailed check changed input or survey")
	}
	if !slices.Equal((profiles.Selection{Services: ids}).Domains(), (profiles.Selection{Services: services}).Domains()) {
		t.Fatal("expansion changed the network scope")
	}
	got := selectedTargets(ctx, ids)
	seen := map[string]string{}
	for _, endpoint := range got {
		if !slices.Contains(ids, endpoint.service) || seen[endpoint.host] != "" {
			t.Fatal("unexpected target", endpoint)
		}
		seen[endpoint.host] = kind(endpoint)
	}
	for host, expected := range map[string]string{
		"www.youtube-nocookie.com": "player", "gateway.discord.gg": "gateway", "auth.openai.com": "tls",
		"api.anthropic.com": "tls", "api2.cursor.sh": "tls", "example.org": "https", "i.ytimg.com": "image",
	} {
		if seen[host] != expected {
			t.Fatalf("want %s = %s, got %v", host, expected, seen)
		}
	}
	only, ids := QualityTargets(ctx, []string{"claude"})
	if rows := selectedTargets(only, ids); len(rows) != 2 || rows[1].host != "api.anthropic.com" {
		t.Fatalf("single-service check widened scope: %v", rows)
	}
}
