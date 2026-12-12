package probe

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestVerifiedHTTPSPageChecks(t *testing.T) {
	const portal = "Возможно, требуется вход в сеть"
	const block = "Возможно, доступ к сайту ограничен"
	pages := map[string]struct{ body, want string }{
		"/ru":         {`<!DOCTYPE html><html lang="ru"><title>Видео</title><body>Войти</body></html>`, ""},
		"/ja":         {"\xef\xbb\xbf" + `<HTML lang="ja"><title>ログイン</title><script>window.labels = ["access denied","captive portal"]</script></HTML>`, ""},
		"/ar":         {`<!doctype html><html dir="rtl"><meta name="description" content="access denied"><title>تسجيل الدخول</title></html>`, ""},
		"/large":      {`<!doctype html><head><style>.x { content: "Access Denied" }</style><!-- network login --><script>` + strings.Repeat("x", 1000), ""},
		"/portal":     {`<html><title>Welcome to a CAPTIVE&nbsp;PORTAL</title><form></form></html>`, portal},
		"/signin":     {`<html><body><h1>Вход в <strong>сеть</strong></h1></body></html>`, portal},
		"/block":      {`<html><title>ACCESS   DENIED</title></html>`, block},
		"/notice":     {`<html><body><p>Доступ к сайту ограничен</p></body></html>`, block},
		"/plain":      {"Доступ запрещён", block},
		"/json":       {`{"error":"unknown","secret":"test"}`, "Неожиданный формат страницы"},
		"/whitespace": {" \r\n\t", "Неожиданный формат страницы"},
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/reject" {
			http.Error(w, "private details", http.StatusForbidden)
			return
		}
		io.WriteString(w, pages[r.URL.Path].body)
	}))
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 2 * time.Second
	target := endpoint{service: "youtube", host: srv.Listener.Addr().String(), mediaType: "text/html"}
	for path, tc := range pages {
		t.Run(path[1:], func(t *testing.T) {
			target.path = path
			if got := check(t.Context(), client, target); got.text != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	// A 403 delivered by the site over TLS is distinct from a proxy refusal.
	target.path = "/reject"
	if got := check(t.Context(), client, target); got != (issue{"http_403", "HTTP 403"}) {
		t.Fatalf("origin: %q", got)
	}
}

func TestProxyStatusIsSanitized(t *testing.T) {
	for status, want := range map[int]string{
		403: "Прокси запретил подключение (CONNECT 403)",
		407: "Прокси требует авторизации (CONNECT 407)",
		502: "Прокси не установил соединение (CONNECT 502)",
		503: "Ошибка прокси (CONNECT 503)",
	} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodConnect {
					t.Errorf("unexpected method %s", r.Method)
				}
				w.Header().Set("Proxy-Authenticate", `Basic realm="private"`)
				http.Error(w, "internal name and diagnostic details", status)
			}))
			defer srv.Close()
			local, err := url.Parse(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			local.User = url.UserPassword("test", "mock-secret")
			tr := newTransport()
			defer tr.CloseIdleConnections()
			tr.Proxy = http.ProxyURL(local)
			report := run(t.Context(), []string{"discord"}, 1, tr)
			if report.Total != 2 || report.Passed != 0 {
				t.Fatal(report)
			}
			for _, r := range report.Results {
				if r.Detail != want || r.Problem != fmt.Sprintf("proxy_%d", status) {
					t.Errorf("got %q, want %q", r.Detail, want)
				}
			}
		})
	}
	if err := tunnelCheck(nil)(t.Context(), nil, nil, &http.Response{StatusCode: 200}); err != nil {
		t.Errorf("successful tunnel rejected: %v", err)
	}
}

func TestOnlyVolnaCanReportUpstreamProxyStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Volna-Proxy-Status", "403")
		http.Error(w, "private details", http.StatusBadGateway)
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	report := Via(t.Context(), []string{"discord"}, 1, addr)
	for _, row := range report.Results {
		if row.Problem != "proxy_403" || !strings.Contains(row.Detail, "CONNECT 403") {
			t.Fatalf("lost upstream rejection: %+v", row)
		}
	}
	// The same endpoint used as an environment proxy must not be trusted,
	// even on loopback or inside a mixed profile.
	proxy, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	tr := newTransport()
	defer tr.CloseIdleConnections()
	tr.Proxy = http.ProxyURL(proxy)
	route(tr, netip.MustParseAddrPort(addr), []string{"discord.com"})
	mixed := run(t.Context(), []string{"discord"}, 1, tr)
	if report.Total != 2 || mixed.Total != 2 || mixed.Results[0].Problem != "proxy_502" || mixed.Results[1].Problem != "proxy_403" {
		t.Fatalf("mixed diagnostics: %+v", mixed)
	}
}

func TestIgnoreInvalidUpstreamStatus(t *testing.T) {
	local := &url.URL{Scheme: "http", Host: "127.0.0.1:41234"}
	for _, values := range [][]string{nil, {"secret"}, {"403", "407"}, {"407 403"}, {"1xx"}, {"099"}, {"600"}, {"200"}, {"4030"}} {
		resp := &http.Response{StatusCode: 502, Header: http.Header{"X-Volna-Proxy-Status": values}}
		err := tunnelCheck(local)(t.Context(), local, nil, resp)
		if got := describe(err); got.code != "proxy_502" {
			t.Errorf("accepted %v: %v", values, got)
		}
	}
}

func TestUntrustedCertificateIsRejected(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("untrusted request reached HTTP")
	}))
	defer srv.Close()
	tr := newTransport()
	defer tr.CloseIdleConnections()
	tr.Proxy = nil
	tr.TLSClientConfig = &tls.Config{RootCAs: x509.NewCertPool()}
	client := &http.Client{Transport: tr, Timeout: 2 * time.Second}
	target := endpoint{host: srv.Listener.Addr().String(), path: "/", mediaType: "text/html"}
	if got := check(t.Context(), client, target); got != (issue{"tls", "Ошибка сертификата TLS"}) {
		t.Fatalf("certificate validation: %v", got)
	}
}
