// Package profiles describes Volna's service-scoped zapret2 presets.
package profiles

import (
	"errors"
	"slices"
	"strings"
)

type Option struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Generated selections combine regular presets, so they are not candidates
// in the benchmark that builds them.
const (
	SmartBrowser = "smart-browser"
	SmartSystem  = "smart-system"
)

var Options = []Option{
	{"split", "Лёгкий", "Разделение TLS на части. Минимум дополнительных пакетов."},
	{"reverse", "Обратный", "Другой порядок отправки частей TLS."},
	{"combined", "Комбинированный", "Дополнительные пакеты и разделение TLS."},
}

var BrowserOptions = []Option{
	{"local", "Стандартный", "Системный DNS и разделение записи TLS."},
	{"secure", "Защищённый DNS", "Запросы к Google по HTTPS и разделение записи TLS."},
}

func Native(profile string) bool {
	return profile == SmartBrowser || profile == "local" || profile == "secure"
}

func For(profile string) []Option {
	if Native(profile) {
		return BrowserOptions
	}
	return Options
}

type Selection struct {
	Profile  string            `json:"profile"`
	Services []string          `json:"services"`
	Routes   map[string]string `json:"routes,omitempty"`
}

func (s Selection) Generated() bool {
	return s.Profile == SmartBrowser || s.Profile == SmartSystem
}

// Route resolves a service or one of its fixed AI providers. Existing AI
// selections have just the "ai" key, which remains the default for all five.
func (s Selection) Route(id string) string {
	service := routeService(id)
	if !slices.Contains(s.Services, service) {
		id = aiAliases[id]
		service = routeService(id)
	}
	if service == "" || !slices.Contains(s.Services, service) {
		return "direct"
	}
	if !s.Generated() {
		return s.Profile
	}
	route, exists := s.Routes[id]
	if !exists && id != service {
		route = s.Routes[service]
	}
	if route != "" {
		return route
	}
	return "direct"
}

// HasRoute checks effective routes of selected services only.
func (s Selection) HasRoute(id string) bool {
	for _, scope := range s.selectedScopes() {
		if s.Route(scope.id) == id {
			return true
		}
	}
	return false
}

// Routed reports whether any part of the service uses an active preset.
func (s Selection) Routed(service string) bool {
	if service != "ai" {
		return s.Route(service) != "direct"
	}
	for _, item := range s.selectedScopes() {
		if CategoryID(item.service) == "ai" && s.Route(item.id) != "direct" {
			return true
		}
	}
	return false
}

// ValidateServices applies the same service and custom-site constraints to
// profiles, measurements and browser tabs.
func ValidateServices(services []string) error {
	const invalid = "Выберите разные сервисы из списка"
	custom := 0
	bundledAI := slices.Contains(services, "ai")
	if len(services) == 0 || len(services) > len(scopes)+MaxCustomSites {
		return errors.New(invalid)
	}
	for i, service := range services {
		if slices.Contains(services[:i], service) {
			return errors.New(invalid)
		}
		if bundledAI && service != "ai" && CategoryID(service) == "ai" {
			return errors.New(invalid)
		}
		if strings.HasPrefix(service, "site:") {
			custom++
			if custom > MaxCustomSites || CustomHost(service) == "" {
				return errors.New("Укажите до четырёх разных общедоступных сайтов вне каталога")
			}
		}
		if service == "" || routeService(service) != service {
			return errors.New("Неизвестный сервис")
		}
	}
	return nil
}

func (s Selection) Validate() error {
	if err := ValidateServices(s.Services); err != nil {
		return err
	}
	valid := func(id string) bool {
		return slices.ContainsFunc(For(s.Profile), func(o Option) bool { return o.ID == id })
	}
	if !s.Generated() {
		if !valid(s.Profile) {
			return errors.New("Неизвестный профиль")
		}
		if s.Routes != nil {
			return errors.New("Обычный профиль не принимает отдельные маршруты")
		}
		return nil
	}
	const missing = "Укажите по одному маршруту для каждого выбранного сервиса"
	for _, service := range s.Services {
		if _, ok := s.Routes[service]; !ok {
			return errors.New(missing)
		}
	}
	active := false
	for id, route := range s.Routes {
		if !slices.Contains(s.Services, routeService(id)) {
			return errors.New(missing)
		}
		if route == "direct" {
			continue
		}
		if !valid(route) {
			return errors.New("Маршрут не соответствует выбранному режиму")
		}
		active = true
	}
	if !active {
		return errors.New("Для прямого подключения ко всем сервисам отключите Волну")
	}
	return nil
}

// The fixed domain lists match subdomains too. Do not include shared parent
// domains like google.com or all of an entire CDN's IP addresses.
const youtube = "youtube.com,youtube-nocookie.com,youtu.be,ytimg.com,googlevideo.com,youtubei.googleapis.com,youtube.googleapis.com,yt3.ggpht.com"
const discord = "discord.com,discord.gg,discordapp.com,discordapp.net,discord.media,discordcdn.com,discordstatus.com,discord.gift,dis.gd"
const openai = "chatgpt.com,openai.com,oaistatic.com,oaiusercontent.com"
const claude = "claude.ai,anthropic.com"
const gemini = "gemini.google.com"
const studio = "aistudio.google.com,generativelanguage.googleapis.com"
const perplexity = "perplexity.ai"
const ai = openai + "," + claude + "," + gemini + "," + studio + "," + perplexity

func routeService(id string) string {
	if CustomHost(id) != "" {
		return id
	}
	for _, scope := range scopes {
		if scope.id == id {
			return scope.service
		}
	}
	return ""
}

// RouteIDs expands selected services into independently measured routes.
// The default route always precedes any provider-specific overrides.
func RouteIDs(services []string) []string {
	var ids []string
	for _, service := range services {
		if CustomHost(service) != "" {
			ids = append(ids, service)
			continue
		}
		for _, scope := range scopes {
			if scope.service == service {
				ids = append(ids, scope.id)
			}
		}
	}
	return ids
}

// AIRoute maps only the exact, fixed AI probe hosts to route keys.
func AIRoute(host string) string {
	for _, scope := range scopes {
		if scope.service == "ai" && scope.probe == host {
			return scope.id
		}
	}
	return ""
}

// DomainGroup lists the suffixes sharing one service and preset.
type DomainGroup struct {
	Service, Route string
	Domains        []string
}

// DomainGroups includes explicit direct routes for PAC exclusions. Coalesce
// adjacent groups to preserve the original host lists of saved profiles.
func (s Selection) DomainGroups() []DomainGroup {
	var groups []DomainGroup
	for _, scope := range s.selectedScopes() {
		route := s.Route(scope.id)
		n := len(groups)
		if n == 0 || groups[n-1].Service != scope.service || groups[n-1].Route != route {
			groups = append(groups, DomainGroup{Service: scope.service, Route: route})
		}
		group := &groups[len(groups)-1]
		group.Domains = append(group.Domains, strings.Split(scope.domains, ",")...)
	}
	return groups
}

func (s Selection) Domains() []string {
	var domains []string
	for _, group := range s.DomainGroups() {
		if group.Route != "direct" {
			domains = append(domains, group.Domains...)
		}
	}
	return domains
}

func (s Selection) Args() ([]string, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	if Native(s.Profile) {
		return nil, errors.New("Встроенный профиль работает без winws2")
	}
	groups := s.DomainGroups()
	var all, others []string
	for i, g := range groups {
		if g.Route == "direct" {
			continue
		}
		// The engine's ^ marker disables automatic suffix matching for
		// user-supplied sites. The marker is never supplied by the UI.
		if strings.HasPrefix(g.Service, "site:") {
			groups[i].Domains[0] = "^" + g.Domains[0]
		}
		all = append(all, g.Domains...)
		if g.Service != "discord" && g.Service != "youtube" {
			others = append(others, g.Domains...)
		}
	}
	domains := strings.Join(all, ",")
	tcp, udp := "443", "443"
	voice := s.Route("discord") != "direct"
	if voice {
		tcp += ",2053,2083,2087,2096,8443"
		udp += ",50000-50100"
	}
	args := []string{
		"--wf-tcp-out=" + tcp, "--wf-udp-out=" + udp,
		"--lua-init=@lua/zapret-lib.lua", "--lua-init=@lua/zapret-antidpi.lua",
	}
	// All presets share QUIC and voice rules. Only TLS processing differs.
	// Emit disjoint TLS host lists in a stable order for generated profiles.
	if s.Generated() {
		first := true
		for _, group := range groups {
			if group.Route == "direct" {
				continue
			}
			if !first {
				args = append(args, "--new")
			}
			first = false
			ports := "443"
			if group.Service == "discord" {
				ports = tcp
			}
			args = appendTLS(args, group.Route, ports, strings.Join(group.Domains, ","))
		}
	} else if voice && len(others) > 0 {
		// Preserve the existing Discord rules without extending its extra
		// TCP ports to any newly selected service.
		original := discord
		if s.Route("youtube") != "direct" {
			original = youtube + "," + discord
		}
		args = appendTLS(args, s.Profile, tcp, original)
		args = appendTLS(append(args, "--new"), s.Profile, "443", strings.Join(others, ","))
	} else {
		args = appendTLS(args, s.Profile, tcp, domains)
	}
	args = append(args, "--new", "--filter-udp=443", "--filter-l7=quic", "--hostlist-domains="+domains,
		"--payload=quic_initial", "--lua-desync=fake:blob=fake_default_quic:repeats=6")
	if voice {
		// Voice discovery has no hostname. Restrict it by protocol AND by port.
		args = append(args, "--new", "--filter-udp=50000-50100", "--filter-l7=discord",
			"--payload=discord_ip_discovery", "--lua-desync=fake:blob=0x0000000000000000:repeats=2")
	}
	return args, nil
}

func appendTLS(args []string, profile, ports, domains string) []string {
	args = append(args, "--filter-tcp="+ports, "--filter-l7=tls", "--hostlist-domains="+domains,
		"--out-range=-d10", "--payload=tls_client_hello")
	switch profile {
	case "split":
		args = append(args, "--lua-desync=multisplit:pos=1,midsld")
	case "reverse":
		args = append(args, "--lua-desync=multidisorder:pos=1,midsld")
	case "combined":
		args = append(args, "--lua-desync=fake:blob=fake_default_tls:tcp_md5:repeats=4",
			"--lua-desync=multidisorder:pos=midsld")
	}
	return args
}
