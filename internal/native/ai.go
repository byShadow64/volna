package native

import (
	"context"
	"errors"

	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/resolver"
)

var errAIMode = errors.New("Для прямого подключения к ИИ нужна отдельная локальная служба")

// ListenAI keeps one PAC URL across restarts of the dedicated browser profile.
// A port conflict must fail before any browser is pointed at that address.
func ListenAI() (*Hub, error) {
	config := aiListenConfig()
	l, err := config.Listen(context.Background(), "tcp4", "127.0.0.1:19088")
	if err != nil {
		return nil, err
	}
	return serve(l, func(ipv6 bool) dialer { return resolver.WithFamily(ipv6) }), nil
}

// StartAI accepts only exact AI probe names. An omitted service remains
// DIRECT in the PAC and its CONNECT requests are refused by this listener.
func (h *Hub) StartAI(families map[string]string) (*Session, error) {
	if h.familyDialer == nil {
		return nil, errAIMode
	}
	selected := make(map[string]string)
	for host, family := range families {
		id := profiles.AIRoute(host)
		if id == "" || family != "tcp4" && family != "tcp6" {
			return nil, errors.New("Проверьте адрес сервиса ИИ и версию IP")
		}
		selected[id] = family
	}
	if len(selected) == 0 {
		return nil, errors.New("Не выбраны сервисы ИИ")
	}

	// Derive suffixes from the same fixed scopes as normal profiles. Set
	// every override explicitly so ChatGPT cannot enable the other groups
	// through the legacy default AI route.
	sel := profiles.Selection{Profile: profiles.SmartBrowser, Services: []string{"ai"}, Routes: make(map[string]string)}
	ids := profiles.RouteIDs(sel.Services)
	var groups []profiles.DomainGroup
	for _, family := range []string{"tcp4", "tcp6"} {
		for _, id := range ids {
			sel.Routes[id] = "direct"
			if selected[id] == family {
				sel.Routes[id] = "local"
			}
		}
		if domains := sel.Domains(); len(domains) != 0 {
			groups = append(groups, profiles.DomainGroup{Service: "ai", Route: family, Domains: domains})
		}
	}
	return h.start(groups)
}
