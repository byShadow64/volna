package profiles

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestAIRoutesAndSavedProfiles(t *testing.T) {
	probes := map[string]string{
		"chatgpt.com": "ai", "claude.ai": "ai-claude", "gemini.google.com": "ai-gemini",
		"aistudio.google.com": "ai-studio", "www.perplexity.ai": "ai-perplexity",
	}
	for host, id := range probes {
		if got := AIRoute(host); got != id {
			t.Errorf("AIRoute(%q) = %q, want %q", host, got, id)
		}
	}
	for _, host := range []string{"", "google.com", "discord.com", "api.openai.com", "perplexity.ai",
		"www.claude.ai", "claude.ai:443", "https://chatgpt.com", "gemini.google.com.invalid", "notchatgpt.com"} {
		if got := AIRoute(host); got != "" {
			t.Errorf("non-probe %q returned %q", host, got)
		}
	}
	for _, saved := range []string{
		`{"profile":"secure","services":["ai"]}`,
		`{"profile":"combined","services":["ai"]}`,
		`{"profile":"smart-browser","services":["ai"],"routes":{"ai":"local"}}`,
		`{"profile":"smart-system","services":["ai"],"routes":{"ai":"reverse"}}`,
	} {
		var s Selection
		if err := json.Unmarshal([]byte(saved), &s); err != nil || s.Validate() != nil {
			t.Fatalf("rejected saved profile %s: %v", saved, err)
		}
		for _, id := range probes {
			if s.Route(id) != s.Route("ai") || !s.HasRoute(s.Route(id)) {
				t.Fatalf("%s not inherited: %s", id, saved)
			}
		}
		if len(s.DomainGroups()) != 1 || strings.Join(s.Domains(), ",") != ai ||
			s.HasRoute("direct") || s.Routed("youtube") || s.Route("ai-unknown") != "direct" {
			t.Fatalf("changed scope: %s", saved)
		}
	}
}

func TestAIOverrideValidation(t *testing.T) {
	for _, s := range []Selection{
		{SmartBrowser, []string{"ai-claude"}, map[string]string{"ai-claude": "local"}},
		{SmartBrowser, []string{"ai", "ai-studio"}, map[string]string{"ai": "local", "ai-studio": "secure"}},
		{SmartBrowser, []string{"youtube"}, map[string]string{"youtube": "local", "ai-gemini": "secure"}},
		{SmartBrowser, []string{"ai"}, map[string]string{"ai-claude": "local"}},
		{SmartBrowser, []string{"ai", "discord"}, map[string]string{"ai": "local", "ai-claude": "secure"}},
		{SmartBrowser, []string{"ai"}, map[string]string{"ai": "local", "ai-claude": ""}},
		{SmartBrowser, []string{"ai"}, map[string]string{"ai": "local", "ai-perplexity": "split"}},
		{SmartBrowser, []string{"ai"}, map[string]string{"ai": "direct", "ai-studio": "direct"}},
		{SmartSystem, []string{"ai"}, map[string]string{"ai": "reverse", "ai-claude": "secure"}},
		{SmartSystem, []string{"ai"}, map[string]string{"ai": "split", "ai-gemini": SmartSystem}},
		{"local", []string{"ai"}, map[string]string{"ai-perplexity": "secure"}},
	} {
		if s.Validate() == nil {
			t.Errorf("accepted invalid selection %+v", s)
		}
		if args, err := s.Args(); err == nil || len(args) != 0 {
			t.Errorf("generated arguments for %+v", s)
		}
	}
	for _, id := range []string{"", "ai-openai", "ai-google", "ai-CLAUDE", "ai-studio ", "ai-claude.evil", "chatgpt.com", "--new"} {
		s := Selection{SmartSystem, []string{"ai"}, map[string]string{"ai": "split", id: "direct"}}
		if s.Validate() == nil || s.Routed(id) {
			t.Errorf("accepted unknown route %q", id)
		}
	}
}

func TestMixedAISystem(t *testing.T) {
	s := Selection{SmartSystem, []string{"ai", "discord"}, map[string]string{
		"ai": "direct", "ai-claude": "reverse", "ai-gemini": "split", "ai-studio": "combined", "discord": "reverse",
	}}
	if !s.Routed("ai") || s.Routed("ai-perplexity") || s.Route("ai") != "direct" || !s.HasRoute("combined") || s.HasRoute("secure") {
		t.Fatal("incorrect effective routes", s)
	}
	want := strings.Join([]string{discord, claude, gemini, studio}, ",")
	if got := strings.Join(s.Domains(), ","); got != want {
		t.Fatalf("wrong scope %q, want %q", got, want)
	}
	args, err := s.Args()
	if err != nil {
		t.Fatal(err)
	}
	blocks := strings.Split(strings.Join(args[4:], " "), " --new ")
	if len(blocks) != 6 || !strings.Contains(blocks[4], "--hostlist-domains="+want+" ") ||
		!strings.Contains(blocks[5], "discord_ip_discovery") {
		t.Fatal("unexpected shared or voice scope", blocks)
	}
	// Each group uses its existing preset, with exactly its own host list.
	for i, group := range []struct{ route, domains string }{
		{"reverse", claude}, {"split", gemini}, {"combined", studio},
	} {
		expected := strings.Join(appendTLS(nil, group.route, "443", group.domains), " ")
		if blocks[i+1] != expected {
			t.Fatalf("wrong provider block %q, want %q", blocks[i+1], expected)
		}
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var restored Selection
	if err := json.Unmarshal(data, &restored); err != nil || !maps.Equal(restored.Routes, s.Routes) {
		t.Fatal(restored, err)
	}
	if next, err := restored.Args(); err != nil || !slices.Equal(args, next) {
		t.Fatalf("saving changed a mixed profile: %v %v", next, err)
	}
}

func TestExplicitAIBypassOverridesDefault(t *testing.T) {
	for family, preset := range map[string]string{SmartBrowser: "secure", SmartSystem: "split"} {
		s := Selection{family, []string{"ai"}, map[string]string{"ai": preset, "ai-claude": "direct", "ai-studio": "direct"}}
		want := strings.Join([]string{openai, gemini, perplexity}, ",")
		if err := s.Validate(); err != nil || strings.Join(s.Domains(), ",") != want ||
			s.Route("ai-perplexity") != preset || s.Route("ai-claude") != "direct" || s.Routed("ai-studio") {
			t.Fatalf("wrong provider exclusions: %+v, %v", s, err)
		}
		if family == SmartSystem {
			args, err := s.Args()
			joined := strings.Join(args, " ")
			for _, host := range strings.Split(claude+","+studio, ",") {
				if err != nil || strings.Contains(joined, host) {
					t.Fatalf("bypassed provider %s in system rules: %s (%v)", host, joined, err)
				}
			}
		}
	}
}

// The optimizer omits overrides that inherit the ChatGPT route. Verify
// every combination after applying the same JSON round trip as a saved plan.
func TestAllGeneratedAIRoutesRoundTrip(t *testing.T) {
	ids := RouteIDs([]string{"ai"})
	if len(ids) != 5 || ids[0] != "ai" {
		t.Fatal(ids)
	}
	for _, family := range []string{SmartBrowser, SmartSystem} {
		choices := []string{"direct"}
		for _, option := range For(family) {
			choices = append(choices, option.ID)
		}
		count := 1
		for range ids {
			count *= len(choices)
		}
		for n := 1; n < count; n++ { // All-direct is not an active profile.
			want := map[string]string{}
			s := Selection{Profile: family, Services: []string{"ai"}, Routes: map[string]string{}}
			index := n
			for _, id := range ids {
				want[id] = choices[index%len(choices)]
				index /= len(choices)
				if id == "ai" || want[id] != want["ai"] {
					s.Routes[id] = want[id]
				}
			}
			data, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			var restored Selection
			if err := json.Unmarshal(data, &restored); err != nil || restored.Validate() != nil {
				t.Fatalf("invalid saved plan %s: %v", data, err)
			}
			for id, expected := range want {
				if got := restored.Route(id); got != expected {
					t.Fatalf("%s changed %s to %s, expected %s", data, id, got, expected)
				}
			}
		}
	}
}

func TestDirectAIWhileOtherServicesAreRouted(t *testing.T) {
	for _, id := range []string{"ai", "chatgpt", "studio"} {
		s := Selection{
			Profile: SmartBrowser, Services: []string{"discord", id},
			Routes: map[string]string{"discord": "local", id: "direct"},
		}
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		if s.Routed("ai") || s.Routed(id) || !s.Routed("discord") {
			t.Fatalf("direct AI service reported as active for %+v", s)
		}
	}
}
