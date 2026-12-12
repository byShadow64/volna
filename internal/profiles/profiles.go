// Package profiles describes Volna's fixed, service-scoped zapret2 presets.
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

// Route returns the regular preset for one service. Missing routes are
// treated as direct here, but Validate rejects incomplete configurations.
func (s Selection) Route(service string) string {
	if !slices.Contains(s.Services, service) {
		return "direct"
	}
	if !s.Generated() {
		return s.Profile
	}
	if route := s.Routes[service]; route != "" {
		return route
	}
	return "direct"
}

func (s Selection) Validate() error {
	if len(s.Services) < 1 || len(s.Services) > 2 || (len(s.Services) == 2 && s.Services[0] == s.Services[1]) {
		return errors.New("Выберите YouTube, Discord или оба сервиса")
	}
	for _, service := range s.Services {
		if service != "youtube" && service != "discord" {
			return errors.New("Неизвестный сервис")
		}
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
	if len(s.Routes) != len(s.Services) {
		return errors.New("Укажите по одному маршруту для каждого выбранного сервиса")
	}
	active := false
	for _, service := range s.Services {
		route := s.Routes[service]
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

func (s Selection) Domains() []string {
	var domains []string
	if s.Route("youtube") != "direct" {
		domains = append(domains, strings.Split(youtube, ",")...)
	}
	if s.Route("discord") != "direct" {
		domains = append(domains, strings.Split(discord, ",")...)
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
	domains := strings.Join(s.Domains(), ",")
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
	if !s.Generated() {
		args = appendTLS(args, s.Profile, tcp, domains)
	} else {
		yt := s.Route("youtube")
		if yt != "direct" {
			args = appendTLS(args, yt, "443", youtube)
		}
		if voice {
			if yt != "direct" {
				args = append(args, "--new")
			}
			args = appendTLS(args, s.Route("discord"), tcp, discord)
		}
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
