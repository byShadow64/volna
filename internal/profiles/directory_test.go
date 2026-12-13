package profiles

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The desktop maps search aliases to IDs but only the core may authorize a
// route. A mismatched domain would silently select a different service.
func TestDesktopDomainOwnership(t *testing.T) {
	code, err := os.ReadFile(filepath.Join("..", "..", "desktop", "SurveyCatalog.cs"))
	if err != nil {
		t.Fatal(err)
	}
	card := regexp.MustCompile(`new SurveyService\("([^"]+)", "([^"]+)", "[^"]+", "([^"]+)",\s*"([^"]+)"\)`)
	seen, names := map[string]bool{}, map[string]string{}
	for _, match := range card.FindAllStringSubmatch(string(code), -1) {
		id, label, aliases, hosts := match[1], match[2], match[3], match[4]
		s := serviceByID(id)
		if seen[id] || s.id == "" || id == "ai" || hosts != s.domains {
			t.Errorf("desktop service %q conflicts with core definition %q", id, s.domains)
		}
		seen[id] = true
		for _, name := range append(strings.Split(aliases, "|"), label) {
			k := strings.ToLower(name)
			if prev := names[k]; prev != "" && prev != id {
				t.Errorf("alias %q used by both %q and %q", name, prev, id)
			}
			names[k] = id
		}
		for host := range strings.SplitSeq(hosts, ",") {
			if Owner(host) != id {
				t.Errorf("host %q is not owned by %q", host, id)
			}
		}
	}
	for _, s := range services {
		if s.id != "ai" && !seen[s.id] {
			t.Errorf("%s is missing from the desktop", s.id)
		}
	}
}

// A catalog update only supplies exact public sites. No item can silently
// acquire the service-wide domain rules of a built-in selection.
func TestBundledDirectory(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "catalog", "services.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(string(data), "\n")
	if len(data) > 12*1024 || len(rows) < 3 || len(rows) > 66 || rows[len(rows)-1] != "" {
		t.Fatal("invalid catalog size, final LF or entry count")
	}
	version, ok := strings.CutPrefix(rows[0], "volna-directory-v1\t")
	n, err := strconv.ParseInt(version, 10, 32)
	if !ok || err != nil || n <= 0 || strconv.FormatInt(n, 10) != version {
		t.Fatalf("invalid revision %q", rows[0])
	}
	var sites []string
	for _, line := range rows[1 : len(rows)-1] {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || fields[0] == "" || fields[2] == "" {
			t.Fatalf("invalid catalog row %q", line)
		}
		host := fields[1]
		id := "site:" + host
		if host == "" || len(host) > 96 || CustomHost(id) != host || CategoryID(id) != "" ||
			slices.Contains(sites, host) || ValidateServices([]string{id}) != nil {
			t.Errorf("repeated or unauthorized site %q", host)
		}
		sites = append(sites, host)
	}
}
