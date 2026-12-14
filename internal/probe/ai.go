package probe

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// CheckAIProxy checks the five public AI pages once through the dedicated
// loopback SOCKS5 listener. The proxy resolves each destination hostname.
func CheckAIProxy(ctx context.Context) Report {
	return CheckAILocal(ctx, 19087)
}

// CheckAILocal accepts only a user-selected, unprivileged loopback SOCKS port.
func CheckAILocal(ctx context.Context, port uint16) Report {
	var dialer net.Dialer
	return checkAIProxy(ctx, port, dialer.DialContext)
}

type dialFunc func(context.Context, string, string) (net.Conn, error)

func checkAIProxy(ctx context.Context, port uint16, dial dialFunc) Report {
	if port < 1024 {
		return Report{Results: []Result{}}
	}
	listener := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port).String()
	tr := proxyTransport(listener, dial)
	defer tr.CloseIdleConnections()
	return run(ctx, []string{"ai"}, 1, tr)
}

func proxyTransport(listener string, dial dialFunc) *http.Transport {
	tr := transportFor(http.ProxyURL(&url.URL{Scheme: "socks5h", Host: listener}))
	// Fail closed even if a future transport change attempts to bypass
	// the proxy. The only permitted socket is the numeric loopback address.
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" || addr != listener {
			return nil, errProxyConfig
		}
		return dial(ctx, network, addr)
	}
	return tr
}

var (
	login     = issue{"login", "Требуется вход в аккаунт"}
	challenge = issue{"challenge", "Требуется проверка в браузере"}
	region    = issue{"region", "Сервис недоступен в вашем регионе"}
)

// Keep ordinary denials as HTTP statuses. Only an explicit notice from the
// origin can distinguish a geographic restriction from an ordinary 403.
func responseInterruption(origin *url.URL, resp *http.Response, kind string) issue {
	if strings.EqualFold(resp.Header.Get("Cf-Mitigated"), "challenge") {
		return challenge
	}
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
		return redirectInterruption(origin, resp.Header.Get("Location"))
	case http.StatusUnauthorized:
		return login
	case 400, 403, 429, 451, 503:
	default:
		return issue{}
	}
	prefix, err := io.ReadAll(io.LimitReader(resp.Body, prefixLimit))
	if err != nil {
		return issue{}
	}
	return interruptionBody(prefix, kind)
}

func interruptionBody(prefix []byte, kind string) issue {
	var denied issue
	switch kind {
	case "application/json", "application/problem+json":
		// Ignore unrelated fields such as URLs, echoed requests or debug data.
		var data map[string]any
		if json.Unmarshal(prefix, &data) != nil {
			return issue{}
		}
		if inner, ok := data["error"].(map[string]any); ok {
			data = inner
		}
		for _, field := range []string{"code", "error", "type", "reason"} {
			value, _ := data[field].(string)
			if regionCode(value) {
				return region
			}
		}
		message, _ := data["message"].(string)
		denied = checkAccess(strings.ToLower(message), "")
	case "text/html", "text/plain", "":
		denied = checkPage(prefix, kind)
	}
	switch denied {
	case region, login, challenge:
		return denied
	}
	return issue{}
}

func regionCode(code string) bool {
	switch code {
	case "unsupported_country_region_territory", "unsupported_country", "unsupported_region",
		"country_not_supported", "region_not_supported", "user_location_not_supported":
		return true
	}
	return false
}

// Inspect the redirect locally. Never follow it or put its URL in a report.
func redirectInterruption(origin *url.URL, location string) issue {
	to, err := origin.Parse(location)
	if err != nil || to.Scheme != "https" || to.User != nil || (to.Port() != "" && to.Port() != "443") {
		return issue{}
	}
	from, host := strings.ToLower(origin.Hostname()), strings.ToLower(to.Hostname())
	path := strings.Trim(strings.ToLower(to.EscapedPath()), "/")
	switch from {
	case "gemini.google.com", "aistudio.google.com", "www.youtube.com", "www.youtube-nocookie.com":
		if host == "accounts.google.com" {
			switch path {
			case "servicelogin", "interactivelogin", "accountchooser", "signin", "signin/v2/identifier",
				"v3/signin/identifier", "v3/signin", "servicelogin/webreauth":
				return login
			}
		}
		if host == "www.google.com" && (path == "sorry" || path == "sorry/index") {
			return challenge
		}
	}
	if host != from && !(from == "chatgpt.com" && host == "auth.openai.com") {
		return issue{}
	}
	switch path {
	case "login", "log-in", "signin", "sign-in", "auth/login", "auth/signin", "u/login":
		return login
	case "unsupported-country", "unsupported-region", "auth/unsupported-country":
		return region
	case "auth/error":
		if regionCode(to.Query().Get("error")) {
			return region
		}
	}
	return issue{}
}
