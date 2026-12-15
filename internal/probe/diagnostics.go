package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
)

// Only fixed codes, statuses and local text may reach the diagnostic report.
type issue struct{ code, text string }

// Keep explicit refusals ahead of transient network errors, regardless of
// the order of the attempts. List codes from lowest to highest priority.
func (p issue) refusalPriority() int {
	return 1 + slices.Index([]string{
		"http_403", "http_429", "http_451", "http_407",
		"proxy_403", "proxy_407", "proxyAuth", "proxyConfig",
		"login", "challenge", "portal", "tls", "region",
	}, p.code)
}

// A browser can handle a login or challenge. In the separate direct AI
// check only, report the failure that prevented using that browser route.
func primaryIssue(failures []issue, allowInteractive bool) issue {
	var selected issue
	for _, p := range failures {
		if allowInteractive && (p == login || p == challenge) {
			continue
		}
		if p.refusalPriority() >= selected.refusalPriority() {
			selected = p
		}
	}
	return selected
}

var (
	errProxyAuth   = errors.New("Прокси с авторизацией не поддерживается")
	errProxyConfig = errors.New("Ошибка настройки прокси")
)

type tunnelFailure int

// Keep the CONNECT status before net/http replaces it with the proxy's
// potentially private reason phrase. Only our own proxy may report an
// additional upstream status on its 502 response.
func tunnelCheck(local *url.URL) func(context.Context, *url.URL, *http.Request, *http.Response) error {
	return func(_ context.Context, proxy *url.URL, _ *http.Request, resp *http.Response) error {
		status := resp.StatusCode
		if status == http.StatusOK {
			return nil
		}
		if status == http.StatusBadGateway && local != nil && proxy == local {
			values := resp.Header.Values("X-Volna-Proxy-Status")
			if len(values) == 1 && len(values[0]) == 3 {
				if code, err := strconv.Atoi(values[0]); err == nil && code >= 100 && code <= 599 && code != http.StatusOK {
					status = code
				}
			}
		}
		return tunnelFailure(status)
	}
}

func (status tunnelFailure) Error() string {
	switch status {
	case http.StatusForbidden:
		return "Прокси запретил подключение (CONNECT 403)"
	case http.StatusProxyAuthRequired:
		return "Прокси требует авторизации (CONNECT 407)"
	case http.StatusBadGateway:
		return "Прокси не установил соединение (CONNECT 502)"
	default:
		return fmt.Sprintf("Ошибка прокси (CONNECT %d)", int(status))
	}
}

func describe(err error) issue {
	var tunnel tunnelFailure
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var network net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return issue{"cancelled", "Проверка отменена"}
	case errors.Is(err, errProxyAuth):
		return issue{"proxyAuth", errProxyAuth.Error()}
	case errors.Is(err, errProxyConfig):
		return issue{"proxyConfig", errProxyConfig.Error()}
	case errors.As(err, &tunnel):
		return issue{fmt.Sprintf("proxy_%d", int(tunnel)), tunnel.Error()}
	case errors.As(err, &network) && network.Timeout():
		return issue{"timeout", "Время ожидания истекло"}
	case errors.As(err, &dns):
		return issue{"dns", "Ошибка DNS"}
	case errors.As(err, &cert):
		return issue{"tls", "Ошибка сертификата TLS"}
	default:
		return issue{"network", "Ошибка соединения"}
	}
}
