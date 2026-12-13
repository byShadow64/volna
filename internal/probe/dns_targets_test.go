package probe

import (
	"maps"
	"slices"
	"testing"
)

func TestDNSHostsMatchServicesAndSymptoms(t *testing.T) {
	ctx := WithSymptoms(t.Context(), map[string]string{
		"youtube": "video", "discord": "voice", "chatgpt": "app", "cursor": "auto", "github": "website",
	})
	services := []string{"youtube", "discord", "chatgpt", "telegram", "cursor", "github", "copilot", "npm", "pypi", "gog", "site:example.org", "site:github.com", "unknown"}
	before := selectedTargets(ctx, services)
	got := DNSHosts(ctx, services)
	want := map[string][]string{
		"video": {"www.youtube.com", "i.ytimg.com", "www.youtube-nocookie.com"},
		"chat":  {"discord.com", "cdn.discordapp.com", "web.telegram.org", "gateway.discord.gg"},
		"ai":    {"chatgpt.com", "auth.openai.com", "api.openai.com", "ws.chatgpt.com"},
		"dev":   {"github.com", "registry.npmjs.org", "pypi.org", "cursor.com", "api.githubcopilot.com", "api2.cursor.sh", "files.pythonhosted.org"},
		"games": {"www.gog.com", "api.gog.com"},
	}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("DNS probes: %v, want %v", got, want)
	}
	if after := selectedTargets(ctx, services); !slices.Equal(before, after) {
		t.Fatal("default developer DNS targets changed the actual HTTPS survey")
	}
	if got := DNSHosts(ctx, []string{"site:example.org", "site:github.com", "not-a-service"}); len(got) != 0 {
		t.Fatalf("unexpected DNS targets for custom sites: %v", got)
	}
	if got := DNSHosts(WithSymptoms(t.Context(), map[string]string{"cursor": "website"}), []string{"cursor"}); !slices.Equal(got["dev"], []string{"cursor.com"}) {
		t.Fatalf("unrequested application check: %v", got)
	}
}
