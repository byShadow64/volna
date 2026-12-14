package profiles

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func expandedSelection() Selection {
	s := Selection{Profile: SmartSystem, Routes: map[string]string{}}
	for i, service := range services {
		if service.id != "ai" {
			s.Services = append(s.Services, service.id)
			s.Routes[service.id] = []string{"split", "reverse", "combined"}[i%3]
		}
	}
	for i := range MaxCustomSites {
		id := fmt.Sprintf("site:site%d.example.com", i)
		s.Services = append(s.Services, id)
		s.Routes[id] = "combined"
	}
	return s
}

// Exercise the longest preset and four different 253-byte hostnames.
func longestSystemSelection() Selection {
	s := expandedSelection()
	for i, id := range s.Services {
		if strings.HasPrefix(id, "site:") {
			delete(s.Routes, id)
			id = "site:" + strings.Repeat(strings.Repeat("x", 63)+".", 3) +
				strings.Repeat("y", 55) + fmt.Sprintf("%02d.com", i)
			s.Services[i] = id
		}
		s.Routes[id] = "combined"
	}
	return s
}

func TestExpandedServices(t *testing.T) {
	s := expandedSelection()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := RouteIDs(s.Services); !slices.Equal(got, s.Services) {
		t.Fatalf("routes = %v", got)
	}
	for _, id := range s.Services {
		u, err := url.Parse(Home(id))
		if err != nil || u.Scheme != "https" || u.Port() != "" || u.User != nil || !s.Routed(id) {
			t.Fatal(id, u, err)
		}
		if host := CustomHost(id); host != "" {
			if host != u.Host || CategoryID(id) != "" || Owner(host) != "" {
				t.Fatal(id, u)
			}
		} else if CategoryID(id) == "" || Owner(u.Host) != id {
			t.Fatal(id, u)
		}
	}
	all := CategoryDomains("")
	if !slices.Equal(CategoryDomains("ai"), strings.Split(ai, ",")) {
		t.Fatal("inconsistent AI bundle")
	}
	for i, name := range all {
		owner := Owner("www." + name)
		if owner == "" || !slices.Contains(CategoryDomains(CategoryID(owner)), name) || slices.Contains(all[:i], name) {
			t.Fatal(name, owner)
		}
	}
	if len(all) == 0 || len(CategoryDomains("unknown")) != 0 {
		t.Fatal(all)
	}
	for _, id := range []string{"site:example.org", "site:foo.github.io", "site:xn--e1afmkfd.xn--p1ai", "site:google.com"} {
		if CustomHost(id) == "" || ValidateServices([]string{id}) != nil {
			t.Errorf("valid custom site %q rejected", id)
		}
	}
	for _, id := range []string{"site:", "site:localhost", "site:site.local", "site:internal.invalid", "site:home.arpa", "site:127.0.0.1", "site:[::1]", "site:co.uk", "site:github.io", "site:google.com:443", "site:foo.bar.com/", "site:EXAmple.com", "site:*.example.com", "site:^example.com", "site:app.com,evil.net", "site:example.com\n--new", "site:пример.рф", "site:xn--a.com", "site:raw.githubusercontent.com", "site:claude.ai", "site:api.openai.com", "ai-studio", "unknown"} {
		if CustomHost(id) != "" || ValidateServices([]string{id}) == nil || Home(id) != "" {
			t.Errorf("invalid site %q accepted", id)
		}
	}
	for _, choices := range [][]string{{"ai", "chatgpt"}, {"claude", "ai"}, {"github", "github"}, {"site:example.com", "site:example.com"}, append(s.Services, "site:another.org")} {
		if ValidateServices(choices) == nil {
			t.Errorf("invalid selection accepted %v", choices)
		}
	}
}

func TestExactSiteScope(t *testing.T) {
	check := func(s Selection) {
		t.Helper()
		args, err := s.Args()
		if err != nil {
			t.Fatal(err)
		}
		for _, block := range strings.Split(strings.Join(args[4:], " "), " --new ") {
			if strings.Contains(block, "example.org") && (!strings.Contains(block, "^example.org") || strings.Contains(block, "2053")) {
				t.Errorf("wrong scope %v", block)
			}
		}
		if strings.Count(strings.Join(args, " "), "^example.org") != 2 || strings.Contains(strings.Join(args, " "), "example.net") {
			t.Fatal(args)
		}
		if !slices.Contains(s.Domains(), "example.org") || slices.Contains(s.Domains(), "^example.org") {
			t.Fatal(s.Domains())
		}
	}
	check(Selection{Profile: "split", Services: []string{"discord", "site:example.org"}})
	check(Selection{Profile: SmartSystem, Services: []string{"discord", "site:example.org", "site:example.net"}, Routes: map[string]string{"discord": "reverse", "site:example.org": "split", "site:example.net": "direct"}})
}

func TestExpandedEngine(t *testing.T) {
	for _, s := range []Selection{expandedSelection(), longestSystemSelection()} {
		args, err := s.Args()
		if err != nil {
			t.Fatal(err)
		}
		if n := len(strings.Join(args, " ")); n >= 32000 {
			t.Fatalf("command too long: %d", n)
		}
		engineDryRun(t, args)
	}
}

func matchingMediaRules(args []string, host string) []string {
	var matches []string
	var protocol string
	for _, arg := range args {
		if name, ok := strings.CutPrefix(arg, "--filter-l7="); ok {
			protocol = name
		}
		if list, ok := strings.CutPrefix(arg, "--hostlist-domains="); ok {
			for suffix := range strings.SplitSeq(list, ",") {
				if host == suffix || strings.HasSuffix(host, "."+suffix) {
					matches = append(matches, protocol)
				}
			}
		}
	}
	return matches
}

// A larger selection may append TLS rules and expand the shared QUIC list.
// It must keep the original rules for the two media services unchanged.
func TestExpandedMediaRoutes(t *testing.T) {
	media := map[string]string{
		"www.youtube.com": "youtube", "www.youtube-nocookie.com": "youtube",
		"i.ytimg.com": "youtube", "rr1---sn-test.googlevideo.com": "youtube",
		"youtubei.googleapis.com": "youtube", "gateway.discord.gg": "discord",
		"cdn.discordapp.com": "discord", "media.discordapp.net": "discord",
	}
	routes := []string{"direct"}
	for _, option := range Options {
		routes = append(routes, option.ID)
	}
	for _, yt := range routes {
		for _, dc := range routes {
			s := expandedSelection()
			s.Routes["youtube"], s.Routes["discord"] = yt, dc
			slices.Reverse(s.Services)
			full, err := s.Args()
			if err != nil {
				t.Fatal(err)
			}
			for host, id := range media {
				want := []string{"tls", "quic"}
				if s.Routes[id] == "direct" {
					want = nil
				}
				if got := matchingMediaRules(full, host); Owner(host) != id || !slices.Equal(got, want) {
					t.Fatalf("%s via %s matched %v, want %v", host, s.Routes[id], got, want)
				}
			}
			if yt == "direct" && dc == "direct" {
				continue // A standalone all-direct plan does not launch the engine.
			}
			pair, err := (Selection{Profile: SmartSystem, Services: []string{"youtube", "discord"},
				Routes: map[string]string{"youtube": yt, "discord": dc}}).Args()
			if err != nil {
				t.Fatal(err)
			}
			// Compare the selectors, original TLS blocks, QUIC actions and
			// voice discovery. Skip only the expanded QUIC host list.
			i, j := slices.Index(pair, "--filter-udp=443"), slices.Index(full, "--filter-udp=443")
			if i < 1 || j <= i || i+3 > len(pair) || j+3 > len(full) || !slices.Equal(pair[:i], full[:i]) ||
				!slices.Equal(pair[i:i+2], full[j:j+2]) || !slices.Equal(pair[i+3:], full[j+3:]) {
				t.Fatalf("media filters changed for YouTube %s and Discord %s", yt, dc)
			}
		}
	}
}

func TestEquivalentAIFormats(t *testing.T) {
	bundle := Selection{Profile: SmartSystem, Services: []string{"ai"}, Routes: map[string]string{"ai": "direct", "ai-claude": "reverse", "ai-studio": "split"}}
	single := Selection{Profile: SmartSystem, Services: []string{"chatgpt", "claude", "gemini", "studio", "perplexity"}, Routes: map[string]string{"chatgpt": "direct", "claude": "reverse", "gemini": "direct", "studio": "split", "perplexity": "direct"}}
	for _, s := range []Selection{bundle, single} {
		if s.Validate() != nil || !s.Routed("ai") || !s.Routed("claude") || !s.Routed("ai-studio") || s.Routed("chatgpt") || s.Routed("ai-perplexity") {
			t.Fatal(s)
		}
		for _, id := range append(RouteIDs(bundle.Services), RouteIDs(single.Services)...) {
			if bundle.Route(id) != single.Route(id) {
				t.Fatalf("different effective route %s", id)
			}
		}
	}
	if !slices.Equal(bundle.Domains(), single.Domains()) {
		t.Fatal(bundle.Domains(), single.Domains())
	}
	bundle.Routes["claude"] = "reverse"
	single.Routes["ai-claude"] = "reverse"
	if bundle.Validate() == nil || single.Validate() == nil {
		t.Fatal("mixed key formats accepted")
	}
}
