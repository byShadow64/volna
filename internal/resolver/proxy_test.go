package resolver

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

func testProxy(t *testing.T, addr string, secure bool) *Resolver {
	t.Helper()
	r := New(secure)
	p, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	r.proxy = http.ProxyURL(p)
	r.lookup = func(context.Context, string) ([]netip.Addr, time.Duration, error) {
		t.Error("unexpected direct DNS")
		return nil, 0, errDNS
	}
	r.dial = func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("unexpected dial")
		return nil, errDial
	}
	return r
}

func TestProxy(t *testing.T) {
	for _, tc := range []struct {
		host, reply string
		status      int
	}{
		{"Discord.COM", "200 OK\r\n\r\nhello", 0},
		{"CHATGPT.com", "200 OK\r\n\r\nhello", 0},
		{"api.openai.com", "200 OK\r\n\r\nhello", 0},
		{"claude.ai", "403 Forbidden\r\n\r\n", 403},
		{"discord.com", "407 secret\r\nProxy-Authenticate: Basic realm=private\r\n\r\n", 407},
		{"www.youtube.com", "502 Bad Gateway\r\n\r\n", 502},
		{"discord.com", "999 Invalid\r\n\r\n", 0},
		{"discord.com", "200 OK\r\nX-Large: " + strings.Repeat("x", 20<<10) + "\r\n\r\n", 0},
	} {
		r := testProxy(t, "http://proxy.example:8080", false)
		done := make(chan struct{})
		attempts := 0
		r.dial = func(_ context.Context, network, addr string) (net.Conn, error) {
			attempts++
			if attempts != 1 || network != "tcp" || addr != "proxy.example:8080" {
				t.Fatal(network, addr)
			}
			client, server := net.Pipe()
			go func() {
				defer close(done)
				defer server.Close()
				req, err := http.ReadRequest(bufio.NewReader(server))
				if err != nil || req.Method != "CONNECT" || req.RequestURI != strings.ToLower(tc.host)+":443" || req.Host != req.RequestURI || req.Header.Get("Proxy-Authorization") != "" {
					t.Errorf("%v %v", req, err)
					return
				}
				io.WriteString(server, "HTTP/1.1 "+tc.reply)
				io.Copy(io.Discard, server)
			}()
			return client, nil
		}
		c, err := r.Dial(t.Context(), tc.host)
		if status := ProxyStatus(err); status != tc.status {
			t.Fatalf("status %d, want %d", status, tc.status)
		}
		if strings.HasSuffix(tc.reply, "hello") {
			if err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 5)
			if _, err := io.ReadFull(c, b); err != nil || string(b) != "hello" {
				t.Fatal(string(b), err)
			}
			c.Close()
		} else if !errors.Is(err, errProxy) || err.Error() != errProxy.Error() || ProxyStatus(fmt.Errorf("wrapped: %w", err)) != tc.status {
			t.Fatal("proxy rejection not sanitized or lost while wrapping")
		}
		<-done
	}
}

func TestRejectProxy(t *testing.T) {
	for _, tc := range []struct {
		proxy, host string
		secure      bool
		want        error
	}{
		{"http://proxy.example", "discord.com", true, errSecureProxy},
		{"http://proxy.example", "other.example", false, errProxy},
		{"http://proxy.example", "fakechatgpt.com", false, errProxy},
		{"http://proxy.example", "claude.ai.example", false, errProxy},
		{"http://proxy.example", "google.com", false, errProxy},
		{"http://proxy.example", "api.openai.com", true, errSecureProxy},
		{"http://user:pw@proxy.example", "discord.com", false, errProxy},
		{"socks5://proxy.example", "www.youtube.com", false, errProxy},
	} {
		r := testProxy(t, tc.proxy, tc.secure)
		if _, err := r.Dial(t.Context(), tc.host); err != tc.want {
			t.Fatal(err)
		}
	}
}

func TestRejectUntrustedProxyTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("untrusted proxy accepted")
	}))
	defer server.Close()
	r := testProxy(t, server.URL, false)
	r.dial = (&net.Dialer{}).DialContext
	if _, err := r.Dial(t.Context(), "youtube.com"); err != errProxy {
		t.Fatal(err)
	}
}

func TestProxyCancel(t *testing.T) {
	r := testProxy(t, "http://proxy.example", false)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client, server := net.Pipe()
	defer server.Close()
	r.dial = func(context.Context, string, string) (net.Conn, error) { return client, nil }
	go func() { http.ReadRequest(bufio.NewReader(server)); cancel() }()
	if _, err := r.Dial(ctx, "discord.com"); err == nil {
		t.Fatal("cancelled tunnel opened")
	}
}
