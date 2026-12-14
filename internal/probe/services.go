package probe

import (
	"context"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/resolver"
)

type symptomsKey struct{}
type tunnelKey struct{}

// WithSymptoms associates the same immutable set of service checks with every
// baseline, candidate and confirmation in an evaluation. No request path or
// network address comes from a symptom or other free text.
func WithSymptoms(ctx context.Context, choices map[string]string) context.Context {
	if len(choices) == 0 {
		return ctx
	}
	return context.WithValue(ctx, symptomsKey{}, maps.Clone(choices))
}

const (
	gatewayProbe = "discord-hello"
	tlsProbe     = "tls"
	siteProbe    = "public-site"
)

var extendedTargets = []endpoint{
	{"telegram", "web.telegram.org", "/k/", "text/html"},
	{"github", "github.com", "/", "text/html"},
	{"gitlab", "gitlab.com", "/gitlab-org/gitlab", "text/html"},
	{"npm", "registry.npmjs.org", "/-/ping", "application/json"},
	{"pypi", "pypi.org", "/", "text/html"},
	{"cursor", "cursor.com", "/", "text/html"},
	{"copilot", "api.githubcopilot.com", "/_ping", "text/plain"},
	{"steam", "store.steampowered.com", "/", "text/html"},
	{"epic", "store.epicgames.com", "/", "text/html"},
	{"gog", "www.gog.com", "/en/", "text/html"},
}

// Application checks intentionally stop at public infrastructure. An HTTPS
// page, a validated API certificate and a gateway hello are different facts.
var applicationTargets = []endpoint{
	{"discord", "gateway.discord.gg", "/?v=10&encoding=json", gatewayProbe},
	{"chatgpt", "auth.openai.com", "/", tlsProbe},
	{"chatgpt", "api.openai.com", "/", tlsProbe},
	{"chatgpt", "ws.chatgpt.com", "/", tlsProbe},
	{"claude", "api.anthropic.com", "/", tlsProbe},
	{"studio", "generativelanguage.googleapis.com", "/", tlsProbe},
	{"perplexity", "api.perplexity.ai", "/", tlsProbe},
	{"cursor", "api2.cursor.sh", "/", tlsProbe},
	{"github", "api.github.com", "/", tlsProbe},
	{"gitlab", "registry.gitlab.com", "/v2/", tlsProbe},
	{"pypi", "files.pythonhosted.org", "/", tlsProbe},
	{"steam", "steamcommunity.com", "/", "text/html"},
	{"gog", "api.gog.com", "/", tlsProbe},
}

var playerTarget = endpoint{"youtube", "www.youtube-nocookie.com", "/embed/M7lc1UVf-VE", "text/html"}

// AllHosts lists every built-in measurement host for the proxy environment
// check. Custom hosts are excluded from external proxy resolution.
func AllHosts() []string {
	hosts := Hosts()
	for _, target := range extendedTargets {
		hosts = append(hosts, target.host)
	}
	for _, target := range applicationTargets {
		hosts = append(hosts, target.host)
	}
	return append(hosts, playerTarget.host)
}

func selectedTargets(ctx context.Context, services []string) []endpoint {
	symptoms, _ := ctx.Value(symptomsKey{}).(map[string]string)
	var selected []endpoint
	for _, target := range targets {
		if target.service == "ai" && !slices.Contains(services, "ai") {
			target.service = profiles.Owner(target.host)
		}
		if slices.Contains(services, target.service) {
			selected = append(selected, target)
		}
	}
	for _, target := range extendedTargets {
		if slices.Contains(services, target.service) {
			selected = append(selected, target)
		}
	}
	for _, target := range applicationTargets {
		code := symptoms[target.service]
		application := code == "app" || code == "disconnect" || code == "latency"
		call := target.service == "discord" && (code == "voice" || code == "video")
		if slices.Contains(services, target.service) && (application || call) {
			selected = append(selected, target)
		}
	}
	if slices.Contains(services, "youtube") {
		switch symptoms["youtube"] {
		case "auto", "video", "app", "disconnect", "latency":
			selected = append(selected, playerTarget)
		}
	}
	var sites []string
	for _, id := range services {
		if host := profiles.CustomHost(id); host != "" && !slices.Contains(sites, host) && len(sites) < profiles.MaxCustomSites {
			sites = append(sites, host)
			selected = append(selected, endpoint{id, host, "/", siteProbe})
		}
	}
	return selected
}

// Custom direct probes must not connect to a private DNS answer. Use Volna's
// bounded dual-stack resolver to check every resolved IP before dialing it.
// The only alternative is the exact loopback listener supplied by ViaExcept.
// An arbitrary proxy might resolve the name to an address we cannot validate.
func customTransport(ctx context.Context, source *http.Transport) *http.Transport {
	tr := source.Clone()
	tunnel, _ := ctx.Value(tunnelKey{}).(netip.AddrPort)
	tr.Proxy = func(req *http.Request) (*url.URL, error) {
		if source.Proxy == nil {
			return nil, nil
		}
		proxy, err := source.Proxy(req)
		if err != nil || proxy == nil {
			return proxy, err
		}
		if !tunnel.IsValid() || proxy.Host != tunnel.String() || proxy.Scheme != "http" || proxy.User != nil {
			return nil, errProxyConfig
		}
		return proxy, nil
	}
	r := resolver.New(false)
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if tunnel.IsValid() && addr == tunnel.String() {
			return (&net.Dialer{Timeout: probeTimeout}).DialContext(ctx, "tcp4", addr)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil || port != "443" || profiles.CustomHost("site:"+host) == "" {
			return nil, errProxyConfig
		}
		return r.Dial(ctx, host)
	}
	return tr
}

func kind(target endpoint) string {
	switch target.mediaType {
	case tlsProbe:
		return "tls"
	case gatewayProbe:
		return "gateway"
	case "image/jpeg", "image/png":
		return "image"
	}
	if strings.HasPrefix(target.path, "/embed/") {
		return "player"
	}
	return "https"
}
