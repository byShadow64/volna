package resolver

import (
	"bufio"
	"context"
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
	for _, reply := range []string{"200 OK\r\n\r\nhello", "403 Forbidden\r\n\r\n", "200 OK\r\nX-Large: " + strings.Repeat("x", 20<<10) + "\r\n\r\n"} {
		r := testProxy(t, "http://proxy.example:8080", false)
		done := make(chan struct{})
		r.dial = func(_ context.Context, network, addr string) (net.Conn, error) {
			if network != "tcp" || addr != "proxy.example:8080" {
				t.Fatal(network, addr)
			}
			client, server := net.Pipe()
			go func() {
				defer close(done)
				defer server.Close()
				req, err := http.ReadRequest(bufio.NewReader(server))
				if err != nil || req.Method != "CONNECT" || req.RequestURI != "discord.com:443" || req.Host != req.RequestURI || req.Header.Get("Proxy-Authorization") != "" {
					t.Errorf("%v %v", req, err)
					return
				}
				io.WriteString(server, "HTTP/1.1 "+reply)
				io.Copy(io.Discard, server)
			}()
			return client, nil
		}
		c, err := r.Dial(t.Context(), "Discord.COM")
		if strings.HasSuffix(reply, "hello") {
			if err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 5)
			if _, err := io.ReadFull(c, b); err != nil || string(b) != "hello" {
				t.Fatal(string(b), err)
			}
			c.Close()
		} else if err != errProxy {
			t.Fatal(err)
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
