package profiles

import (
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
	both := []string{"youtube", "discord"}
	for _, option := range For(family) {
		routes = append(routes, option.ID)
		for _, services := range [][]string{{"youtube"}, {"discord"}, both} {
			name := option.ID + "-" + strings.Join(services, "-")
			t.Run(name, func(t *testing.T) {
				run(t, Selection{Profile: option.ID, Services: services})
			})
			if len(services) == 1 {
				t.Run(family+"-"+name, func(t *testing.T) {
					run(t, Selection{Profile: family, Services: services, Routes: map[string]string{services[0]: option.ID}})
				})
			}
		}
	}
	for _, yt := range routes {
		for _, dc := range routes {
			if yt == "direct" && dc == "direct" {
				continue
			}
			t.Run(family+"-"+yt+"-"+dc, func(t *testing.T) {
				run(t, Selection{Profile: family, Services: both, Routes: map[string]string{"youtube": yt, "discord": dc}})
			})
		}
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
		for service, host := range map[string]string{"youtube": "youtube.com", "discord": "discord.com"} {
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
}

func TestProfiles(t *testing.T) {
	selections(t, SmartSystem, func(t *testing.T, s Selection) {
		args, err := s.Args()
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(args, " ")
		yt, dc := s.Route("youtube"), s.Route("discord")
		if yt == "direct" && strings.Contains(joined, "youtube") {
			t.Fatal(joined)
		}
		if dc == "direct" && (strings.Contains(joined, "discord") || strings.Contains(joined, "50000") || strings.Contains(joined, "2053")) {
			t.Fatal(joined)
		}

		// Global selectors and shared actions must never be duplicated.
		tlsCount := 1
		if s.Generated() && yt != "direct" && dc != "direct" {
			tlsCount++
		}
		if strings.Count(joined, "--wf-") != 2 || strings.Count(joined, "--lua-init=") != 2 ||
			strings.Count(joined, "--hostlist-domains=") != tlsCount+1 ||
			strings.Count(joined, "--filter-l7=tls") != tlsCount ||
			strings.Count(joined, "--filter-l7=quic --hostlist-domains="+strings.Join(s.Domains(), ",")) != 1 ||
			(dc != "direct" && strings.Count(joined, "discord_ip_discovery") != 1) {
			t.Fatal(joined)
		}
		if s.Generated() {
			// Each service's TLS block must match its standalone profile
			// exactly, including its own port set, domains and actions.
			blocks := strings.Split(strings.Join(args[4:], " "), " --new ")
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
		// Optional official engine syntax check on Linux. Only WinDivert's two
		// platform-specific selectors are replaced. No packet interception.
		if root := os.Getenv("ZAPRET2_TEST_DIR"); root != "" {
			cmd := exec.Command(filepath.Join(root, "binaries/linux-x86_64/nfqws2"), append([]string{"--dry-run", "--qnum=1"}, args[2:]...)...)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
		}
	})
}
