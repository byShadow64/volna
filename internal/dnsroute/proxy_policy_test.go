package dnsroute

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
)

func TestDoHRejectsProxyCredentialsBeforeRoundTrip(t *testing.T) {
	tr := newProviderTransport()
	direct, proxied := 0, 0
	tr.direct = roundTrip(func(*http.Request) (*http.Response, error) {
		direct++
		return nil, errDNS
	})
	tr.proxied = roundTrip(func(*http.Request) (*http.Response, error) {
		proxied++
		return nil, errDNS
	})
	req, _ := http.NewRequest(http.MethodPost, providers["google"], nil)
	for _, user := range []*url.Userinfo{url.User(""), url.User("test"), url.UserPassword("test", "synthetic")} {
		tr.selectProxy = http.ProxyURL(&url.URL{Scheme: "https", Host: "proxy.invalid", User: user})
		if _, err := tr.RoundTrip(req); err != errDNS || direct != 0 || proxied != 0 {
			t.Fatal("DoH attempted to connect with an authenticated proxy configured")
		}
	}
	tr.selectProxy = func(*http.Request) (*url.URL, error) {
		return nil, errors.New("private configuration details")
	}
	if _, err := tr.RoundTrip(req); err != errProvider || direct != 0 || proxied != 0 {
		t.Fatal("proxy selection error was not sanitized")
	}
	// A matched NO_PROXY exception is a nil proxy with no error.
	tr.selectProxy = http.ProxyURL(nil)
	if _, err := tr.RoundTrip(req); err != errDNS || direct != 1 || proxied != 0 {
		t.Fatal("explicit proxy exclusion ignored")
	}
}
