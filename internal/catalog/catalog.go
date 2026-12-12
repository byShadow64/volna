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
	samples  [2]string
}

// A category owns each listed hostname and its subdomains. Keep shared parent
// domains out of this list and reuse the service definitions in profiles.
var Categories = []Category{
	{
		ID: "ai", Name: "Искусственный интеллект",
		Examples: "ChatGPT, OpenAI, Claude, Gemini, Perplexity",
		Domains: []string{
			"chatgpt.com", "openai.com", "oaistatic.com", "oaiusercontent.com",
			"claude.ai", "anthropic.com", "gemini.google.com", "aistudio.google.com",
			"generativelanguage.googleapis.com", "perplexity.ai",
		},
		samples: [2]string{"chatgpt.com", "claude.ai"},
	},
	{
		ID: "video", Name: "Видео", Examples: "YouTube, YouTube Music",
		Domains: (profiles.Selection{Services: []string{"youtube"}}).Domains(),
		samples: [2]string{"www.youtube.com", "i.ytimg.com"},
	},
	{
		ID: "chat", Name: "Общение", Examples: "Discord, Telegram",
		Domains: append((profiles.Selection{Services: []string{"discord"}}).Domains(),
			"telegram.org", "telegram.me", "t.me", "telegram-cdn.org"),
		samples: [2]string{"discord.com", "web.telegram.org"},
	},
	{
		ID: "dev", Name: "Разработка", Examples: "GitHub, GitLab, npm, PyPI",
		Domains: []string{
			"github.com", "githubassets.com", "githubusercontent.com", "gitlab.com",
			"npmjs.com", "npmjs.org", "pypi.org", "files.pythonhosted.org",
		},
		samples: [2]string{"github.com", "gitlab.com"},
	},
	{
		ID: "games", Name: "Игры", Examples: "Steam, Epic Games, GOG",
		Domains: []string{
			"steampowered.com", "steamcommunity.com", "steamstatic.com", "steamcontent.com",
			"epicgames.com", "gog.com",
		},
		samples: [2]string{"store.steampowered.com", "store.epicgames.com"},
	},
}

var providers = dnsroute.Providers()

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

// Validate accepts only resolved routes, including an empty plan for removal.
func (p Plan) Validate() error {
	for id, result := range p {
		if !slices.ContainsFunc(Categories, func(c Category) bool { return c.ID == id }) ||
			!slices.Contains(providers, result.Provider) || result.Backup == result.Provider ||
			(result.Backup != "" && !slices.Contains(providers, result.Backup)) {
			return errors.New("Проверьте категорию и выбор серверов DNS")
		}
	}
	return nil
}

// Domains uses catalog order for stable rule generation.
func (p Plan) Domains() []string {
	var domains []string
	for _, c := range Categories {
		if slices.Contains(providers, p[c.ID].Provider) {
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
		provider := p[c.ID].Provider
		if !slices.Contains(providers, provider) {
			continue
		}
		for _, domain := range c.Domains {
			if host == domain || strings.HasSuffix(host, "."+domain) {
				return dnsroute.Route{Primary: provider, Backup: p[c.ID].Backup}
			}
		}
	}
	return dnsroute.Route{}
}
