package profiles

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRejected(t *testing.T) {
	one := []string{"youtube"}
	both := []string{"youtube", "discord"}
	for _, s := range []Selection{
		{Profile: "split"},
		{Profile: "split", Services: []string{"youtube", "youtube"}},
		{Profile: "local", Services: []string{"ai", "youtube", "ai"}},
		{Profile: "split", Services: []string{"ai", "youtube", "discord", "ai"}},
		{Profile: "secure", Services: []string{"ai", "youtube", "other"}},
		{Profile: "--new", Services: []string{"discord"}},
		{Profile: "split", Services: []string{"discord,foo"}},
		{Profile: "split", Services: []string{"--lua-init=foo"}},
		{Profile: "local", Services: one, Routes: map[string]string{}},
		{Profile: "combined", Services: one, Routes: map[string]string{"youtube": "split"}},
		{Profile: SmartSystem, Services: one},
		{Profile: SmartSystem, Services: one, Routes: map[string]string{"youtube": "split", "discord": "direct"}},
		{Profile: SmartSystem, Services: both, Routes: map[string]string{"youtube": "split", "other": "reverse"}},
		{Profile: SmartBrowser, Services: both, Routes: map[string]string{"youtube": "local"}},
		{Profile: SmartBrowser, Services: both, Routes: map[string]string{"youtube": "local", "discord": ""}},
		{Profile: SmartBrowser, Services: one, Routes: map[string]string{"youtube": "split"}},
		{Profile: SmartSystem, Services: one, Routes: map[string]string{"youtube": "secure"}},
		{Profile: SmartSystem, Services: one, Routes: map[string]string{"youtube": SmartSystem}},
		{Profile: SmartBrowser, Services: one, Routes: map[string]string{"youtube": SmartBrowser}},
		{Profile: SmartSystem, Services: one, Routes: map[string]string{"youtube": "--new"}},
		{Profile: SmartSystem, Services: one, Routes: map[string]string{"youtube": "direct"}},
		{Profile: SmartBrowser, Services: both, Routes: map[string]string{"youtube": "direct", "discord": "direct"}},
		{Profile: SmartSystem, Services: []string{"youtube", "discord", "ai"}, Routes: map[string]string{"youtube": "split", "discord": "direct"}},
		{Profile: SmartBrowser, Services: []string{"ai"}, Routes: map[string]string{"ai": "reverse"}},
	} {
		if s.Validate() == nil {
			t.Errorf("validated %+v", s)
		}
		if args, err := s.Args(); err == nil || len(args) != 0 {
			t.Errorf("accepted %+v", s)
		}
	}
}

// Exercise every selection in each family, including a direct route paired
// with an active one. The Windows dry-run uses this same table.
func selections(t *testing.T, family string, run func(*testing.T, Selection)) {
	t.Helper()
	routes := []string{"direct"}
	for _, option := range For(family) {
		routes = append(routes, option.ID)
	}
	for _, services := range [][]string{
		{"youtube"}, {"discord"}, {"ai"}, {"youtube", "discord"},
		{"ai", "youtube"}, {"discord", "ai"}, {"ai", "discord", "youtube"},
	} {
		name := strings.Join(services, "-")
		for _, option := range For(family) {
			t.Run(option.ID+"-"+name, func(t *testing.T) {
				run(t, Selection{Profile: option.ID, Services: services})
			})
		}
		selected := make(map[string]string)
		var visit func(int, string, bool)
		visit = func(i int, label string, active bool) {
			if i == len(services) {
				if active {
					t.Run(label, func(t *testing.T) {
						run(t, Selection{Profile: family, Services: services, Routes: maps.Clone(selected)})
					})
				}
				return
			}
			for _, route := range routes {
				selected[services[i]] = route
				visit(i+1, label+"-"+route, active || route != "direct")
			}
		}
		visit(0, family+"-"+name, false)
	}
}

func TestBrowserRoutes(t *testing.T) {
	if !Native(SmartBrowser) || Native(SmartSystem) || !slices.Equal(For(SmartBrowser), BrowserOptions) || !slices.Equal(For(SmartSystem), Options) {
		t.Fatal("generated profiles must select the corresponding preset family")
	}
	selections(t, SmartBrowser, func(t *testing.T, s Selection) {
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Args(); err == nil {
			t.Fatal("browser mode cannot start winws2")
		}
		for service, host := range map[string]string{"youtube": "youtube.com", "discord": "discord.com", "ai": "chatgpt.com"} {
			want := "direct"
			if slices.Contains(s.Services, service) {
				want = s.Profile
				if s.Generated() {
					want = s.Routes[service]
				}
			}
			if s.Route(service) != want || slices.Contains(s.Domains(), host) != (want != "direct") {
				t.Fatalf("wrong route or domain list for %s: %+v", service, s)
			}
		}
	})
}

func TestDomainScope(t *testing.T) {
	// The resolver requests a bare service's domain list without picking a preset.
	bare := Selection{Services: []string{"youtube"}}
	if strings.Join(bare.Domains(), ",") != youtube {
		t.Fatal("bare selection lost its domain list")
	}
	incomplete := Selection{Profile: SmartBrowser, Services: []string{"discord", "youtube"},
		Routes: map[string]string{"youtube": "local"}}
	if incomplete.Route("discord") != "direct" || !slices.Equal(incomplete.Domains(), bare.Domains()) {
		t.Fatal("a missing route expanded the domain list")
	}
	want := []string{"chatgpt.com", "openai.com", "oaistatic.com", "oaiusercontent.com", "claude.ai", "anthropic.com",
		"gemini.google.com", "aistudio.google.com", "generativelanguage.googleapis.com", "perplexity.ai"}
	if domains := (Selection{Services: []string{"ai"}}).Domains(); !slices.Equal(domains, want) {
		t.Fatal("unexpected AI domain scope", domains)
	}
}

func TestProfiles(t *testing.T) {
	selections(t, SmartSystem, func(t *testing.T, s Selection) {
		args, err := s.Args()
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(args, " ")
		yt, dc, assistant := s.Route("youtube"), s.Route("discord"), s.Route("ai")
		if yt == "direct" && strings.Contains(joined, "youtube") {
			t.Fatal(joined)
		}
		if dc == "direct" && (strings.Contains(joined, "discord") || strings.Contains(joined, "50000") || strings.Contains(joined, "2053")) {
			t.Fatal(joined)
		}
		for _, host := range strings.Split(ai, ",") {
			if strings.Contains(joined, host) != (assistant != "direct") {
				t.Fatal(host, joined)
			}
		}

		// Global selectors and shared actions must never be duplicated.
		tlsCount := 1
		if s.Generated() {
			tlsCount = 0
			for _, route := range s.Routes {
				if route != "direct" {
					tlsCount++
				}
			}
		} else if dc != "direct" && assistant != "direct" {
			tlsCount++
		}
		if strings.Count(joined, "--wf-") != 2 || strings.Count(joined, "--lua-init=") != 2 ||
			strings.Count(joined, "--hostlist-domains=") != tlsCount+1 ||
			strings.Count(joined, "--filter-l7=tls") != tlsCount ||
			strings.Count(joined, "--filter-l7=quic --hostlist-domains="+strings.Join(s.Domains(), ",")) != 1 ||
			(dc != "direct" && strings.Count(joined, "discord_ip_discovery") != 1) {
			t.Fatal(joined)
		}
		blocks := strings.Split(strings.Join(args[4:], " "), " --new ")
		for _, block := range blocks[:tlsCount] {
			if strings.Contains(block, "chatgpt.com") && !strings.HasPrefix(block, "--filter-tcp=443 ") {
				t.Fatal("unexpected additional AI ports", block)
			}
		}
		if s.Generated() {
			// Each service's TLS block must match its standalone profile
			// exactly, including its own port set, domains and actions.
			for service, route := range s.Routes {
				if route == "direct" {
					continue
				}
				source, err := (Selection{Profile: route, Services: []string{service}}).Args()
				if err != nil {
					t.Fatal(err)
				}
				tls, _, _ := strings.Cut(strings.Join(source[4:], " "), " --new ")
				if !slices.Contains(blocks, tls) {
					t.Fatalf("missing TLS block for %s: %s", service, joined)
				}
			}
		}
		engineDryRun(t, args)
	})
}

func engineDryRun(t *testing.T, args []string) {
	t.Helper()
	// Optional official engine syntax check on Linux. Only WinDivert's two
	// platform-specific selectors are replaced. No packet interception.
	if root := os.Getenv("ZAPRET2_TEST_DIR"); root != "" {
		cmd := exec.Command(filepath.Join(root, "binaries/linux-x86_64/nfqws2"), append([]string{"--dry-run", "--qnum=1"}, args[2:]...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
}
