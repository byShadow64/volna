package native

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/profiles"
)

type testDial func(context.Context, string) (net.Conn, error)

func (f testDial) Dial(ctx context.Context, name string) (net.Conn, error) {
	return f(ctx, name)
}

// Never use a real resolver or an external endpoint in these tests.
func testHub(t *testing.T, dial testDial) *Hub {
	t.Helper()
	h, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	h.newDialer = func(bool) dialer { return dial }
	t.Cleanup(func() { h.Close() })
	if !strings.HasPrefix(h.addr, "127.0.0.1:") || h.Address() != "" {
		t.Fatal("proxy should listen only on loopback and start inactive")
	}
	return h
}

func start(t *testing.T, h *Hub, profile string) *Session {
	t.Helper()
	s, err := h.Start(profiles.Selection{Profile: profile, Services: []string{"youtube"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Stop() })
	return s
}

func TestSessionAndPAC(t *testing.T) {
	h := testHub(t, nil)
	request := func(host string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://"+host+"/volna.pac", nil))
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("PAC response: HTTP %d, headers %v", w.Code, w.Header())
		}
		return w
	}
	request(h.addr, http.StatusServiceUnavailable)
	if _, err := h.Start(profiles.Selection{Profile: "split", Services: []string{"youtube"}}); err == nil {
		t.Fatal("external engine profile accepted")
	}
	var secure bool
	h.newDialer = func(mode bool) dialer { secure = mode; return nil }
	s := start(t, h, "secure")
	if !secure {
		t.Fatal("wrong DNS mode")
	}
	if _, err := h.Start(profiles.Selection{Profile: "local", Services: []string{"discord"}}); err == nil {
		t.Fatal("second simultaneous session accepted")
	}
	request("wrong.example", http.StatusForbidden)
	w := request(h.Address(), http.StatusOK)
	if got := w.Header().Get("Content-Type"); got != "application/x-ns-proxy-autoconfig" {
		t.Fatalf("PAC media type = %q", got)
	}
	domains, _ := json.Marshal(profiles.Selection{Services: []string{"youtube"}}.Domains())
	pac := w.Body.String()
	for _, part := range []string{"FindProxyForURL", string(domains), "https:", "wss:", "DIRECT", "PROXY " + h.Address()} {
		if !strings.Contains(pac, part) {
			t.Errorf("missing PAC component %q", part)
		}
	}
	if strings.Contains(pac, "discord.com") {
		t.Fatal("PAC includes an unselected service")
	}
	if err := s.Stop(); err != nil || h.Address() != "" {
		t.Fatalf("stop: %v, address %q", err, h.Address())
	}
	request(h.addr, http.StatusServiceUnavailable)
	start(t, h, "local")
	if secure {
		t.Fatal("secure mode leaked across sessions")
	}
	s.Stop()
	request(h.addr, http.StatusOK)
	h.Close()
	if _, err := h.Start(profiles.Selection{Profile: "local", Services: []string{"youtube"}}); err == nil {
		t.Fatal("started a session with a closed listener")
	}
}

func TestPACDecisions(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is optional for PAC behavior checks")
	}
	// Execute the actual PAC with the browser's suffix predicate, offline.
	const checks = `
function dnsDomainIs(host, suffix) { return host.endsWith(suffix); }
const proxy = "PROXY " + process.argv[2];
const mixed = process.argv[3] === "generated";
for (const [url, expected] of [
    ["https://youtube.com/", proxy],
    ["https://WWW.YOUTUBE.COM:443/watch", proxy],
    ["wss://stream.youtube.com/", proxy],
    ["https://video.googlevideo.com/", proxy],
    ["https://youtube.com:8443/", "DIRECT"],
    ["http://youtube.com/", "DIRECT"],
    ["https://notyoutube.com/", "DIRECT"],
    ["https://youtube.com.other.example/", "DIRECT"],
    ["https://discord.com/", "DIRECT"],
    ["wss://gateway.discord.gg/", "DIRECT"],
    ["https://chatgpt.com/", "DIRECT"],
    ["https://claude.ai/", mixed ? proxy : "DIRECT"],
    ["https://api.anthropic.com/", mixed ? proxy : "DIRECT"],
    ["https://gemini.google.com/", "DIRECT"],
    ["https://generativelanguage.googleapis.com/", mixed ? proxy : "DIRECT"],
    ["https://accounts.google.com/", "DIRECT"],
    ["https://www.perplexity.ai/", "DIRECT"],
    ["https://127.0.0.1/", "DIRECT"],
]) {
    const host = new URL(url).hostname;
    const actual = FindProxyForURL(url,host);
    if (actual !== expected) throw Error(url + " returned " + actual);
}
`
	for name, sel := range map[string]profiles.Selection{
		"local": {Profile: "local", Services: []string{"youtube"}},
		"generated": {Profile: profiles.SmartBrowser, Services: []string{"youtube", "discord", "ai"},
			Routes: map[string]string{"youtube": "secure", "discord": "direct", "ai": "direct",
				"ai-claude": "local", "ai-studio": "secure"}},
		"dns-only": {},
	} {
		t.Run(name, func(t *testing.T) {
			h := testHub(t, nil)
			if sel.Profile == "" {
				if err := h.SetDNS(catalog.Plan{"video": {Provider: "quad9"}}); err != nil {
					t.Fatal(err)
				}
			} else if _, err := h.Start(sel); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://"+h.Address()+"/volna.pac", nil))
			// Evaluate a file instead of piping the script to a just-started
			// runtime. Cold starts on hosted Windows VMs can exceed five seconds.
			file := filepath.Join(t.TempDir(), "check.cjs")
			if err := os.WriteFile(file, []byte(w.Body.String()+checks), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, node, file, h.Address(), name)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("PAC evaluation: %v\n%s", errors.Join(err, ctx.Err()), out)
			}
		})
	}
}

func TestSmartBrowserRoutes(t *testing.T) {
	for _, tc := range []struct{ youtube, discord, ai string }{
		{"local", "secure", ""}, {"secure", "local", ""}, {"local", "local", ""},
		{"direct", "local", ""}, {"secure", "direct", ""},
		{"local", "direct", "secure"}, {"secure", "local", "direct"}, {"secure", "secure", "secure"},
	} {
		t.Run(strings.TrimSuffix(tc.youtube+"-"+tc.discord+"-"+tc.ai, "-"), func(t *testing.T) {
			h := testHub(t, nil)
			var called string
			created := make(map[string]int)
			h.newDialer = func(secure bool) dialer {
				mode := "local"
				if secure {
					mode = "secure"
				}
				created[mode]++
				return testDial(func(context.Context, string) (net.Conn, error) {
					called = mode
					return nil, errors.New("offline test")
				})
			}
			sel := profiles.Selection{
				Profile: profiles.SmartBrowser, Services: []string{"discord", "youtube"},
				Routes: map[string]string{"youtube": tc.youtube, "discord": tc.discord},
			}
			if tc.ai != "" {
				sel.Services = append(sel.Services, "ai")
				sel.Routes["ai"] = tc.ai
			}
			s, err := h.Start(sel)
			if err != nil {
				t.Fatal(err)
			}
			// A running session must not retain caller-owned route maps.
			routes := maps.Clone(sel.Routes)
			clear(sel.Routes)
			var wantDirect []string
			wantResolvers := make(map[string]int)
			for _, service := range sel.Services {
				mode := routes[service]
				domains := profiles.Selection{Services: []string{service}}.Domains()
				wantCode, wantCall := http.StatusBadGateway, mode
				if mode == "direct" {
					wantDirect = append(wantDirect, domains...)
					wantCode, wantCall = http.StatusForbidden, ""
				} else {
					wantResolvers[mode] = 1
				}
				for _, domain := range domains {
					for _, host := range []string{domain, "www." + domain} {
						called = ""
						w := httptest.NewRecorder()
						h.ServeHTTP(w, httptest.NewRequest(http.MethodConnect, host+":443", nil))
						if w.Code != wantCode || called != wantCall {
							t.Errorf("%s should use %s, got HTTP %d and dialer %q", host, mode, w.Code, called)
						}
					}
				}
			}
			if !maps.Equal(created, wantResolvers) {
				t.Fatalf("resolvers = %v, want %v", created, wantResolvers)
			}
			got := h.DirectHosts()
			if !slices.Equal(got, wantDirect) {
				t.Fatalf("direct hosts = %v, want %v", got, wantDirect)
			}
			if len(got) > 0 {
				got[0] = "changed"
				if !slices.Equal(h.DirectHosts(), wantDirect) {
					t.Fatal("direct routes must be isolated and use no resolver")
				}
			}
			s.Stop()
			if len(h.DirectHosts()) != 0 {
				t.Fatal("direct hosts retained after stop")
			}
		})
	}
}

func TestRejectBeforeDial(t *testing.T) {
	h := testHub(t, func(context.Context, string) (net.Conn, error) {
		t.Fatal("denied request caused an upstream dial")
		return nil, nil
	})
	start(t, h, "local")
	for _, host := range []string{
		"youtube.com", "youtube.com:80", "youtube.com:8443", "youtube.com:0443",
		"notyoutube.com:443", "youtube.com.other.example:443", "discord.com:443",
		"127.0.0.1:443", "[::1]:443", "example.com:443",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodConnect, host, nil))
		if w.Code != http.StatusForbidden {
			t.Errorf("CONNECT %s: HTTP %d", host, w.Code)
		}
	}
	for name, modify := range map[string]func(*http.Request){
		"method":   func(r *http.Request) { r.Method = http.MethodGet },
		"payload":  func(r *http.Request) { r.ContentLength = 1 },
		"chunked":  func(r *http.Request) { r.TransferEncoding = []string{"chunked"} },
		"conflict": func(r *http.Request) { r.URL.Host = "other.example:443" },
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodConnect, "youtube.com:443", nil)
		modify(r)
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("invalid %s: HTTP %d", name, w.Code)
		}
	}
}

func TestDialErrorAndCapacity(t *testing.T) {
	calls := 0
	h := testHub(t, func(ctx context.Context, name string) (net.Conn, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || name != "www.youtube.com" {
			t.Fatal("expected a bounded dial to the normalized host")
		}
		return nil, errors.New("private upstream error")
	})
	start(t, h, "local")
	call := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodConnect, "WWW.YOUTUBE.COM:443", nil))
		return w
	}
	if w := call(); w.Code != http.StatusBadGateway || w.Header().Get("X-Volna-Proxy-Status") != "" ||
		strings.Contains(w.Body.String(), "private") || len(h.slots) != 0 {
		t.Fatalf("failed dial: %d %q, slots %d", w.Code, w.Body, len(h.slots))
	}
	for range cap(h.slots) {
		h.slots <- struct{}{}
	}
	if w := call(); w.Code != http.StatusServiceUnavailable || calls != 1 {
		t.Fatalf("saturated proxy: HTTP %d, dials %d", w.Code, calls)
	}
}

func TestMalformedClientHello(t *testing.T) {
	for _, raw := range []string{
		"", "GET /", "\x16\x03\x01", "\x16\x02\x00\x00\x06abcdef",
		"\x16\x03\x03\x40\x01", "\x16\x03\x03\x00\x05abcde",
		"\x16\x03\x03\x00\x06abc", "\x16\x03\x03\x00\x06abcdef",
	} {
		var out bytes.Buffer
		if err := forwardHello(bufio.NewReader(strings.NewReader(raw)), &out, "youtube.com", true); err == nil || out.Len() != 0 {
			t.Errorf("forwarded invalid record %x", raw)
		}
	}
}

// Connect a real loopback client to the proxy, with a pipe in place of
// the remote endpoint so the test observes every upstream byte.
func tunnel(t *testing.T) (*Hub, *Session, net.Conn, net.Conn) {
	t.Helper()
	up, peer := net.Pipe()
	t.Cleanup(func() { up.Close(); peer.Close() })
	h := testHub(t, func(context.Context, string) (net.Conn, error) { return up, nil })
	s := start(t, h, "local")
	c, err := net.DialTimeout("tcp4", h.Address(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(4 * time.Second))
	peer.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err := io.WriteString(c, "CONNECT www.youtube.com:443 HTTP/1.1\r\nHost: www.youtube.com:443\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: http.MethodConnect})
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT: %v, %v", resp, err)
	}
	return h, s, c, peer
}

func TestRejectMismatchedSNI(t *testing.T) {
	for _, name := range []string{"other.youtube.com", "discord.com", "127.0.0.1"} {
		t.Run(name, func(t *testing.T) {
			_, _, c, peer := tunnel(t)
			// A numeric ServerName causes Go to omit SNI entirely.
			client := tls.Client(c, &tls.Config{ServerName: name})
			if err := client.Handshake(); err == nil {
				t.Fatal("unexpected successful handshake")
			}
			if n, err := peer.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
				t.Fatalf("expected upstream EOF with no payload, got %d bytes and %v", n, err)
			}
		})
	}
}

func TestClosePendingTunnels(t *testing.T) {
	for _, action := range []string{"stop", "close"} {
		t.Run(action, func(t *testing.T) {
			h, s, client, peer := tunnel(t)
			if action == "stop" {
				s.Stop()
			} else {
				h.Close()
			}
			select {
			case <-s.Done():
			case <-time.After(time.Second):
				t.Fatal("session was not cancelled")
			}
			for _, conn := range []net.Conn{client, peer} {
				if n, err := conn.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
					t.Errorf("expected tunnel EOF, got %d bytes and %v", n, err)
				}
			}
		})
	}
}

func testCertificate(t *testing.T, host string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	raw, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: key}
}

func TestStopEstablishedTunnel(t *testing.T) {
	const host = "www.youtube.com"
	h, s, browser, upstream := tunnel(t)
	cert := testCertificate(t, host)
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	server := tls.Server(upstream, &tls.Config{Certificates: []tls.Certificate{cert}})
	client := tls.Client(browser, &tls.Config{ServerName: host, RootCAs: roots})
	ready := make(chan error, 1)
	go func() { ready <- server.Handshake() }()
	if err := client.Handshake(); err != nil {
		t.Fatal(err)
	}
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	for _, conn := range []*tls.Conn{client, server} {
		if n, err := conn.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
			t.Errorf("expected EOF after stop, got %d bytes and %v", n, err)
		}
	}
	deadline := time.Now().Add(time.Second)
	for len(h.slots) > 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if n := len(h.slots); n != 0 {
		t.Errorf("%d active tunnels after cancellation", n)
	}
}

func TestConcurrentEndToEndTLS(t *testing.T) {
	const host = "www.youtube.com"
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.TLS.ServerName != host || r.Host != host || r.Method != http.MethodPost {
			http.Error(w, "unexpected origin request", http.StatusBadRequest)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read error", http.StatusBadRequest)
			return
		}
		w.Header().Set("X-Origin-TLS", tls.VersionName(r.TLS.Version))
		w.Write(data)
	}))
	origin.TLS = &tls.Config{Certificates: []tls.Certificate{testCertificate(t, host)}}
	origin.StartTLS()
	t.Cleanup(origin.Close)
	roots := x509.NewCertPool()
	roots.AddCert(origin.Certificate())
	h := testHub(t, func(ctx context.Context, name string) (net.Conn, error) {
		if name != host {
			return nil, fmt.Errorf("unexpected destination %q", name)
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", origin.Listener.Addr().String())
	})
	start(t, h, "local")
	proxy := &url.URL{Scheme: "http", Host: h.Address()}
	for _, version := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		for i := range 3 {
			t.Run(fmt.Sprintf("%s/%d", tls.VersionName(version), i), func(t *testing.T) {
				t.Parallel()
				tr := &http.Transport{
					Proxy:           http.ProxyURL(proxy),
					TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: version, MaxVersion: version},
				}
				defer tr.CloseIdleConnections()
				client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
				payload := bytes.Repeat([]byte{0, 0xff, byte(i), byte(version), '\n', '\r'}, 20000)
				res, err := client.Post("https://"+host+"/echo", "application/octet-stream", bytes.NewReader(payload))
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				got, err := io.ReadAll(res.Body)
				if err != nil || res.StatusCode != http.StatusOK || !bytes.Equal(got, payload) {
					t.Fatalf("echo mismatch: status %d, bytes %d, error %v", res.StatusCode, len(got), err)
				}
				if res.Header.Get("X-Origin-TLS") != tls.VersionName(version) || res.TLS == nil ||
					res.TLS.Version != version || len(res.TLS.VerifiedChains) == 0 ||
					!res.TLS.PeerCertificates[0].Equal(origin.Certificate()) {
					t.Fatal("expected verified end-to-end TLS with the origin certificate")
				}
			})
		}
	}
}
