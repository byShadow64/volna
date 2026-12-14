// Package catalog scopes encrypted DNS to a fixed list of service domains.
// Selection probes DNS responses only. It never requests the sites themselves.
package catalog

import (
	"errors"
	"slices"
	"strings"

	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/netguard"
	"github.com/byShadow64/volna/internal/profiles"
)

const Notice = "Проверяем только ответы DNS. Смена DNS не меняет ваш IP-адрес и не снимает региональные ограничения по IP."

type Category struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Examples string   `json:"examples"`
	Domains  []string `json:"domains"`
	samples  []string
	focus    int // number of selected names at the front of samples
}

// Categories assign each listed hostname and its subdomains to one group. Keep shared parent
// domains out of this list and reuse the service definitions in profiles.
var Categories = []Category{
	{
		ID: "ai", Name: "Искусственный интеллект",
		Examples: "ChatGPT, OpenAI, Claude, Gemini, AI Studio, Perplexity",
		Domains:  profiles.CategoryDomains("ai"),
		samples:  []string{"chatgpt.com", "claude.ai", "gemini.google.com", "aistudio.google.com", "www.perplexity.ai"},
	},
	{
		ID: "video", Name: "Видео", Examples: "YouTube, YouTube Music",
		Domains: profiles.CategoryDomains("video"),
		samples: []string{"www.youtube.com", "i.ytimg.com"},
	},
	{
		ID: "chat", Name: "Общение", Examples: "Discord, Telegram",
		Domains: profiles.CategoryDomains("chat"),
		samples: []string{"discord.com", "web.telegram.org"},
	},
	{
		ID: "dev", Name: "Разработка", Examples: "GitHub, GitLab, npm, PyPI, Cursor, Copilot",
		Domains: profiles.CategoryDomains("dev"),
		samples: []string{"github.com", "gitlab.com"},
	},
	{
		ID: "games", Name: "Игры", Examples: "Steam, Epic Games, GOG",
		Domains: profiles.CategoryDomains("games"),
		samples: []string{"store.steampowered.com", "store.epicgames.com"},
	},
}

var (
	providers     = dnsroute.Providers()
	autoProviders = dnsroute.AutomaticProviders()
)

type Result struct {
	Backup   string `json:"backup,omitempty"`
	Provider string `json:"provider"`
	Ms       int    `json:"ms"`
	Passed   int    `json:"passed"`
	Total    int    `json:"total"`
}

type Plan map[string]Result

func Validate(choices map[string]string) error {
	if len(choices) == 0 {
		return errors.New("Выберите хотя бы одну категорию для DNS")
	}
	for id, provider := range choices {
		if !slices.ContainsFunc(Categories, func(c Category) bool { return c.ID == id }) {
			return errors.New("Неизвестная категория DNS")
		}
		if provider != "auto" && !slices.Contains(providers, provider) {
			return errors.New("Выберите автоматический подбор или DNS из списка")
		}
	}
	return nil
}

// A manually selected provider must remain the only destination of its
// route. A backup indicates an automatic pair, so both must be eligible.
func (r Result) validRoute() bool {
	if r.Backup == "" {
		return slices.Contains(providers, r.Provider)
	}
	return r.Provider != r.Backup && dnsroute.Automatic(r.Provider) && dnsroute.Automatic(r.Backup)
}

// Matches checks a resolved route against the original user choice.
// Even a provider eligible for automatic selection must stay exclusive
// when selected by name.
func (r Result) Matches(choice string) bool {
	if choice == "auto" {
		return r.validRoute() && dnsroute.Automatic(r.Provider)
	}
	return r.Provider == choice && r.Backup == "" && r.validRoute()
}

// Validate accepts only resolved routes, including an empty plan for removal.
func (p Plan) Validate() error {
	for id, result := range p {
		if !slices.ContainsFunc(Categories, func(c Category) bool { return c.ID == id }) ||
			!result.validRoute() {
			return errors.New("Проверьте категорию и выбор серверов DNS")
		}
	}
	return nil
}

// Domains uses catalog order for stable rule generation.
func (p Plan) Domains() []string {
	var domains []string
	for _, c := range Categories {
		if p[c.ID].validRoute() {
			domains = append(domains, c.Domains...)
		}
	}
	return domains
}

// Provider takes a DNS hostname, never a URL, IP or host:port pair.
func (p Plan) Provider(host string) string {
	return p.Route(host).Primary
}

func (p Plan) Route(host string) dnsroute.Route {
	host = strings.TrimSuffix(host, ".")
	if !netguard.ValidName(host) {
		return dnsroute.Route{}
	}
	host = strings.ToLower(host)
	for _, c := range Categories {
		result := p[c.ID]
		if !result.validRoute() {
			continue
		}
		for _, domain := range c.Domains {
			if host == domain || strings.HasSuffix(host, "."+domain) {
				return dnsroute.Route{Primary: result.Provider, Backup: result.Backup}
			}
		}
	}
	return dnsroute.Route{}
}
