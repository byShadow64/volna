package profiles

import (
	"slices"
	"strings"

	"github.com/byShadow64/volna/internal/netguard"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

const MaxCustomSites = 4

// The browser, probe, DNS and system profiles must agree on domain ownership.
// Keep the original aggregate "ai" selection for saved profiles and also
// support individual sites. Never select both representations at once.
type serviceInfo struct {
	id, category, home, domains string
}

var services = [...]serviceInfo{
	{"youtube", "video", "www.youtube.com/", youtube},
	{"discord", "chat", "discord.com/app", discord},
	{"ai", "ai", "chatgpt.com/", ai},
	{"chatgpt", "ai", "chatgpt.com/", openai},
	{"claude", "ai", "claude.ai/", claude},
	{"gemini", "ai", "gemini.google.com/", gemini},
	{"studio", "ai", "aistudio.google.com/welcome", studio},
	{"perplexity", "ai", "www.perplexity.ai/", perplexity},
	{"telegram", "chat", "web.telegram.org/", "telegram.org,telegram.me,t.me,telegram-cdn.org"},
	{"github", "dev", "github.com/", "github.com,githubassets.com,githubusercontent.com"},
	{"gitlab", "dev", "gitlab.com/", "gitlab.com"},
	{"npm", "dev", "www.npmjs.com/", "npmjs.com,npmjs.org"},
	{"pypi", "dev", "pypi.org/", "pypi.org,files.pythonhosted.org"},
	{"cursor", "dev", "cursor.com/", "cursor.com,cursor.sh,cursorapi.com"},
	{"copilot", "dev", "githubcopilot.com/", "githubcopilot.com,githubcopilot.net"},
	{"steam", "games", "store.steampowered.com/", "steampowered.com,steamcommunity.com,steamstatic.com,steamcontent.com"},
	{"epic", "games", "store.epicgames.com/", "epicgames.com"},
	{"gog", "games", "www.gog.com/", "gog.com"},
}

func serviceByID(id string) serviceInfo {
	for _, service := range services {
		if service.id == id {
			return service
		}
	}
	return serviceInfo{}
}

// CategoryID returns an empty category for custom sites. They must never
// acquire global DNS overrides through a user-supplied hostname.
func CategoryID(id string) string { return serviceByID(id).category }

// CategoryDomains returns new slices, in stable order, without AI duplicates.
func CategoryDomains(category string) []string {
	var result []string
	for _, service := range services {
		if service.id != "ai" && (category == "" || service.category == category) {
			result = append(result, strings.Split(service.domains, ",")...)
		}
	}
	return result
}

// Home returns an HTTPS URL for a built-in or a single exact custom host.
func Home(id string) string {
	if s := serviceByID(id); s.home != "" {
		return "https://" + s.home
	}
	if host := CustomHost(id); host != "" {
		return "https://" + host + "/"
	}
	return ""
}

var owners = func() map[string]string {
	m := make(map[string]string)
	for _, service := range services {
		if service.id != "ai" {
			for domain := range strings.SplitSeq(service.domains, ",") {
				m[domain] = service.id
			}
		}
	}
	return m
}()

// Owner returns the individual built-in service for a canonical hostname.
func Owner(host string) string {
	for host != "" {
		if id := owners[host]; id != "" {
			return id
		}
		_, host, _ = strings.Cut(host, ".")
	}
	return ""
}

// CustomHost accepts only the canonical ASCII form produced by the desktop.
// A public suffix alone (including private hosting suffixes), a made-up TLD,
// and a name already owned by a fixed service are not new sites. A successful
// check is insufficient to dial: resolved addresses are checked separately.
func CustomHost(id string) string {
	host, ok := strings.CutPrefix(id, "site:")
	if !ok || !netguard.ValidName(host) || host != strings.ToLower(host) || Owner(host) != "" {
		return ""
	}
	if ascii, err := idna.Lookup.ToASCII(host); err != nil || host != ascii {
		return ""
	}
	tld := host[strings.LastIndexByte(host, '.')+1:]
	if _, icann := publicsuffix.PublicSuffix(tld); !icann || tld == "arpa" {
		return ""
	}
	if _, err := publicsuffix.EffectiveTLDPlusOne(host); err != nil {
		return ""
	}
	return host
}

type scope struct{ service, id, probe, domains string }

var scopes = func() []scope {
	var all []scope
	for _, s := range services {
		if s.id == "ai" {
			for _, child := range services {
				if child.category == "ai" && child.id != "ai" {
					key := "ai-" + child.id
					if child.id == "chatgpt" {
						key = "ai"
					}
					host, _, _ := strings.Cut(child.home, "/")
					all = append(all, scope{s.id, key, host, child.domains})
				}
			}
		} else {
			all = append(all, scope{s.id, s.id, "", s.domains})
		}
	}
	return all
}()

// A saved group and the individual AI choices name the same five routes.
// For comparisons, their effective routes must remain equivalent even when
// the user switches format by changing a symptom. Validation still requires
// route keys to match the selection's own format.
var aiAliases = func() map[string]string {
	aliases := make(map[string]string)
	for _, item := range scopes {
		if item.service == "ai" {
			single := Owner(item.probe)
			aliases[single], aliases[item.id] = item.id, single
		}
	}
	return aliases
}()

func (s Selection) selectedScopes() []scope {
	selected := make([]scope, 0, len(s.Services))
	for _, item := range scopes {
		if slices.Contains(s.Services, item.service) {
			selected = append(selected, item)
		}
	}
	for _, id := range s.Services {
		if host := CustomHost(id); host != "" {
			selected = append(selected, scope{id, id, host, host})
		}
	}
	return selected
}
