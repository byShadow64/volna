package resolver

import (
	"bufio"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/synctest"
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
		{"discord.com", "201 Created\r\n\r\nhello", 0},
		{"discord.com", "204 No Content\r\n\r\nhello", 0},
		{"discord.com", "103 Early Hints\r\n\r\nHTTP/1.1 200 OK\r\n\r\nhello", 0},
		{"discord.com", "100 Continue\r\n\r\nHTTP/1.1 103 Early Hints\r\n\r\nHTTP/1.1 407 Denied\r\n\r\n", 407},
		{"discord.com", "101 Switching Protocols\r\n\r\nHTTP/1.1 200 OK\r\n\r\n", 101},
		{"discord.com", strings.Repeat("103 Early Hints\r\n\r\nHTTP/1.1 ", 650) + "200 OK\r\n\r\n", 0},
		{"discord.com", "300 Multiple Choices\r\n\r\n", 300},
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
	if c, err := r.Dial(ctx, "discord.com"); c != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("lost tunnel cancellation", c, err)
	}
}

func TestQueuedProxyUsesCallerDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := testProxy(t, "http://proxy.example", false)
		r.slots = make(chan struct{})
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 125*time.Millisecond)
		defer cancel()
		c, err := r.Dial(ctx, "discord.com")
		if c != nil || err != context.DeadlineExceeded || time.Since(start) != 125*time.Millisecond {
			t.Fatal("proxy queue ignored caller deadline", c, err, time.Since(start))
		}
	})
}

type proxyFailureConn struct {
	net.Conn
	fail   string
	cancel context.CancelFunc
}

func (c proxyFailureConn) SetDeadline(d time.Time) error {
	if c.fail == "start" && !d.IsZero() || c.fail == "clear" && d.IsZero() {
		return io.ErrClosedPipe
	}
	if c.fail == "handoff" && d.IsZero() {
		c.cancel()
	}
	return c.Conn.SetDeadline(d)
}
func (c proxyFailureConn) Write(b []byte) (int, error) {
	if c.fail == "write" {
		return 0, io.ErrClosedPipe
	}
	return c.Conn.Write(b)
}

func TestProxyFailuresReleaseSlots(t *testing.T) {
	for _, fail := range []string{"dial", "start", "write", "clear", "cancel", "handoff", "success"} {
		t.Run(fail, func(t *testing.T) {
			r := testProxy(t, "http://proxy.example", false)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if fail == "cancel" {
				r.slots = make(chan struct{})
				cancel()
			}
			done := make(chan struct{})
			r.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
				if fail == "cancel" || addr != "proxy.example:80" {
					t.Fatal(addr)
				}
				if fail == "dial" {
					return nil, errDial
				}
				client, server := net.Pipe()
				go func() {
					defer close(done)
					defer server.Close()
					if _, err := http.ReadRequest(bufio.NewReader(server)); err == nil {
						io.WriteString(server, "HTTP/1.1 200 OK\r\n\r\n")
					}
					io.Copy(io.Discard, server)
				}()
				return proxyFailureConn{client, fail, cancel}, nil
			}
			c, err := r.Dial(ctx, "discord.com")
			if len(r.slots) != 0 {
				t.Fatal("slot leak")
			}
			if fail == "cancel" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				return
			}
			if fail == "handoff" {
				if c != nil || !errors.Is(err, context.Canceled) {
					t.Fatal("tunnel handed to a canceled caller", c, err)
				}
			} else if fail == "success" {
				if err != nil {
					t.Fatal(err)
				}
				c.Close()
			} else if !errors.Is(err, errProxy) || c != nil {
				t.Fatal(c, err)
			}
			if fail != "dial" {
				select {
				case <-done:
				case <-time.After(3 * time.Second):
					t.Fatal("connection not closed")
				}
			}
		})
	}
}

func TestProxyDefaultTLSPort(t *testing.T) {
	r := testProxy(t, "https://proxy.example", false)
	r.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
		if addr != "proxy.example:443" {
			t.Fatal(addr)
		}
		return nil, errDial
	}
	if _, err := r.Dial(t.Context(), "discord.com"); !errors.Is(err, errProxy) {
		t.Fatal(err)
	}
}

// A subprocess keeps the private test CA out of the parent process and
// system trust store. The client must still validate the proxy's hostname.
func TestTrustedHTTPSProxy(t *testing.T) {
	if os.Getenv("VOLNA_TEST_TLS_PROXY") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTrustedHTTPSProxy$", "-test.timeout=15s")
		cmd.Env = append(os.Environ(), "VOLNA_TEST_TLS_PROXY=1", "GODEBUG=x509usefallbackroots=1", "GORACE=atexit_sleep_ms=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "CONNECT" || req.RequestURI != "discord.com:443" {
			t.Error(req.Method, req.RequestURI)
			http.Error(w, "invalid request", 400)
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		rw.WriteString("HTTP/1.1 200 OK\r\n\r\nhello")
		rw.Flush()
		io.Copy(io.Discard, conn)
	}))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	x509.SetFallbackRoots(pool)
	r := testProxy(t, srv.URL, false)
	r.dial = (&net.Dialer{}).DialContext
	c, err := r.Dial(t.Context(), "discord.com")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	b := make([]byte, 5)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "hello" {
		t.Fatal(string(b), err)
	}
}
