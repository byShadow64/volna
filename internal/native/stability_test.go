package native

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
)

// loopbackOrigin accepts only local TCP connections. Both the profile and
// category test resolvers connect here, without performing any DNS lookup.
type loopbackOrigin struct {
	h        *Hub
	listener *net.TCPListener
}

func localOrigin(t *testing.T) loopbackOrigin {
	t.Helper()
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	dial := testDial(func(ctx context.Context, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp4", l.Addr().String())
	})
	h := testHub(t, dial)
	h.newDNSDialer = func(dnsroute.Route) dialer { return dial }
	return loopbackOrigin{h, l}
}

// Establish verified end-to-end TLS over an actual browser-style CONNECT.
// The test controls both application endpoints after the handshake.
func (o loopbackOrigin) pair(t *testing.T, host string, protocols ...string) (*tls.Conn, *tls.Conn) {
	t.Helper()
	c, err := net.DialTimeout("tcp4", o.h.Address(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	deadline := time.Now().Add(60 * time.Second)
	c.SetDeadline(deadline)
	if _, err := fmt.Fprintf(c, "CONNECT %s:443 HTTP/1.1\r\nHost: %s:443\r\n\r\n", host, host); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: http.MethodConnect})
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT: %v, %v", resp, err)
	}
	o.listener.SetDeadline(deadline)
	up, err := o.listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { up.Close() })
	up.SetDeadline(deadline)
	cert := testCertificate(t, host)
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	client := tls.Client(c, &tls.Config{RootCAs: roots, ServerName: host, MinVersion: tls.VersionTLS13, NextProtos: protocols})
	server := tls.Server(up, &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{"h2"}})
	ready := make(chan error, 1)
	go func() { ready <- server.Handshake() }()
	if err := client.Handshake(); err != nil {
		t.Fatal(err)
	}
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	return client, server
}

func TestLargeClientHello(t *testing.T) {
	o := localOrigin(t)
	start(t, o.h, "local")
	// Let Go's TLS stack emit a valid ClientHello spanning multiple records.
	protocols := []string{"h2"}
	for i := range 96 {
		protocols = append(protocols, fmt.Sprintf("test-%d-%s", i, strings.Repeat("x", 192)))
	}
	client, _ := o.pair(t, "www.youtube.com", protocols...)
	if client.ConnectionState().NegotiatedProtocol != "h2" {
		t.Fatal("ALPN mismatch")
	}

	// No record may escape until the full SNI has been verified. A valid
	// multi-record hello must pass through byte-for-byte, without absorbing
	// any bytes which follow it in the same buffered reader.
	var sink helloSink
	tls.Client(&sink, &tls.Config{ServerName: "www.youtube.com", NextProtos: protocols}).Handshake()
	raw := sink.raw.Bytes()
	if len(raw) < 16384 {
		t.Fatal("expected a multi-record handshake")
	}
	for _, tc := range []struct {
		host string
		data []byte
	}{
		{"other.youtube.com", raw},
		{"www.youtube.com", raw[:len(raw)-1]},
	} {
		var out bytes.Buffer
		if err := forwardHello(bufio.NewReader(bytes.NewReader(tc.data)), &out, tc.host, true); err == nil || out.Len() != 0 {
			t.Fatal("incomplete or mismatched ClientHello forwarded")
		}
	}
	var out bytes.Buffer
	reader := bufio.NewReader(io.MultiReader(bytes.NewReader(raw), strings.NewReader("tail")))
	if err := forwardHello(reader, &out, "www.youtube.com", true); err != nil || !bytes.Equal(out.Bytes(), raw) {
		t.Fatalf("multi-record ClientHello changed: %v", err)
	}
	if tail, err := io.ReadAll(reader); err != nil || string(tail) != "tail" {
		t.Fatal("consumed later data")
	}
}

func TestCloseDrainsTunnels(t *testing.T) {
	o := localOrigin(t)
	start(t, o.h, "local")
	for range 8 {
		o.pair(t, "www.youtube.com")
	}
	if err := o.h.Close(); err != nil {
		t.Fatal(err)
	}
	if n := len(o.h.slots); n != 0 {
		t.Fatalf("Close returned with %d active tunnels", n)
	}
}

func halfClosedPair(t *testing.T) (*tls.Conn, *tls.Conn) {
	t.Helper()
	o := localOrigin(t)
	start(t, o.h, "local")
	client, server := o.pair(t, "www.youtube.com")
	// An upload has finished but its response is still streaming.
	if err := client.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if err := client.NetConn().(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, server); err != nil {
		t.Fatal(err)
	}
	return client, server
}

func TestIdleHalfCloseExpires(t *testing.T) {
	if testing.Short() {
		t.Skip("exercises the five-second half-close timeout")
	}
	t.Parallel()
	client, _ := halfClosedPair(t)
	client.SetReadDeadline(time.Now().Add(12 * time.Second))
	if n, err := client.Read(make([]byte, 1)); n != 0 || err == nil || os.IsTimeout(err) {
		t.Fatalf("idle half-close did not drain: %v", err)
	}
}

func TestSlowReplyAfterHalfClose(t *testing.T) {
	if testing.Short() {
		t.Skip("exercises the five-second half-close timeout")
	}
	t.Parallel()
	client, server := halfClosedPair(t)
	ticker := time.NewTicker(800 * time.Millisecond)
	defer ticker.Stop()
	buf := make([]byte, 1024)
	for i := range 8 {
		<-ticker.C
		want := bytes.Repeat([]byte{byte(i)}, len(buf))
		if _, err := server.Write(want); err != nil {
			t.Fatalf("chunk %d write: %v", i, err)
		}
		if _, err := io.ReadFull(client, buf); err != nil || !bytes.Equal(buf, want) {
			t.Fatalf("chunk %d truncated: %v", i, err)
		}
	}
}

func TestConcurrentVideoDownloads(t *testing.T) {
	const host = "media.googlevideo.com"
	const streams, size = 8, 4<<20 + 123
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i ^ i>>9 ^ i>>18)
	}
	want := sha256.Sum256(data)
	ready, release := make(chan struct{}, streams), make(chan struct{})
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.TLS.ServerName != host || r.Header.Get("Range") != fmt.Sprintf("bytes=0-%d", size-1) {
			http.Error(w, "bad segment request", 400)
			return
		}
		ready <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", size-1, size))
		w.Header().Set("Content-Length", fmt.Sprint(size))
		w.WriteHeader(http.StatusPartialContent)
		chunks := []int{1, 37, 1023, 8193, 16384, 16385, 65539}
		for off, i := 0, 0; off < len(data); i++ {
			end := min(off+chunks[i%len(chunks)], len(data))
			if _, err := w.Write(data[off:end]); err != nil {
				return
			}
			if i%len(chunks) == 1 {
				w.(http.Flusher).Flush()
			}
			off = end
		}
	}))
	origin.TLS = &tls.Config{Certificates: []tls.Certificate{testCertificate(t, host)}}
	origin.StartTLS()
	t.Cleanup(origin.Close)
	roots := x509.NewCertPool()
	roots.AddCert(origin.Certificate())
	h := testHub(t, func(ctx context.Context, name string) (net.Conn, error) {
		if name != host {
			return nil, fmt.Errorf("wrong target %s", name)
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", origin.Listener.Addr().String())
	})
	start(t, h, "local")
	proxy := http.ProxyURL(&url.URL{Scheme: "http", Host: h.Address()})
	var wg sync.WaitGroup
	for i := range streams {
		wg.Add(1)
		go func() {
			defer wg.Done()
			version := uint16(tls.VersionTLS12 + i%2)
			tr := &http.Transport{Proxy: proxy, DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: version, MaxVersion: version}}
			req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://"+host+"/video", nil)
			req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", size-1))
			res, err := (&http.Client{Transport: tr, Timeout: 30 * time.Second}).Do(req)
			if err != nil {
				t.Errorf("stream %d: %v", i, err)
				return
			}
			defer res.Body.Close()
			hash := sha256.New()
			n, err := io.Copy(hash, res.Body)
			if res.StatusCode != 206 || res.TLS == nil || res.TLS.Version != version || err != nil || n != size || !bytes.Equal(hash.Sum(nil), want[:]) {
				t.Errorf("stream %d: status %d, bytes %d, error %v", i, res.StatusCode, n, err)
			}
		}()
	}
	deadline := time.After(15 * time.Second)
	for range streams {
		select {
		case <-ready:
		case <-deadline:
			close(release)
			wg.Wait()
			t.Fatal("concurrent streams failed to reach origin")
		}
	}
	close(release)
	for range 10 {
		if err := h.SetDNS(catalog.Plan{"ai": {Provider: "quad9"}}); err != nil {
			t.Error(err)
		}
		if err := h.SetDNS(nil); err != nil {
			t.Error(err)
		}
	}
	wg.Wait()
}

func TestMessageStreamsSurvivePlanUpdates(t *testing.T) {
	o := localOrigin(t)
	s := start(t, o.h, "local")
	plan := catalog.Plan{"ai": {Provider: "google"}, "chat": {Provider: "quad9"}}
	apply := func() {
		t.Helper()
		if err := o.h.SetDNS(plan); err != nil {
			t.Fatal(err)
		}
	}
	apply()
	video, videoPeer := o.pair(t, "www.youtube.com")
	chat, chatPeer := o.pair(t, "gateway.discord.gg")
	ai, aiPeer := o.pair(t, "chatgpt.com")
	// Write/read concurrently in both directions. Keep a session alive
	// beyond all setup deadlines in the optional extended run.
	exchange := func(from, to *tls.Conn, tag byte, i int) error {
		want := bytes.Repeat([]byte{tag, byte(i), byte(i >> 8)}, i%301+1)
		if _, err := from.Write(want); err != nil {
			return err
		}
		got := make([]byte, len(want))
		if _, err := io.ReadFull(to, got); err != nil {
			return err
		}
		if !bytes.Equal(want, got) {
			return fmt.Errorf("message %d corrupted", i)
		}
		return nil
	}
	soak := os.Getenv("VOLNA_NATIVE_SOAK") == "1"
	var wg sync.WaitGroup
	for tag, pair := range [][2]*tls.Conn{{video, videoPeer}, {videoPeer, video}, {chat, chatPeer}, {chatPeer, chat}, {ai, aiPeer}, {aiPeer, ai}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 512 {
				if soak {
					time.Sleep(50 * time.Millisecond)
				}
				if err := exchange(pair[0], pair[1], byte(tag), i); err != nil {
					t.Errorf("channel %d message %d: %v", tag, i, err)
					return
				}
			}
		}()
	}
	for i := range 40 {
		if i%2 == 0 {
			plan["dev"] = catalog.Result{Provider: "cloudflare"}
		} else {
			delete(plan, "dev")
		}
		if err := o.h.SetDNS(plan); err != nil {
			t.Error(err)
		}
		if soak {
			time.Sleep(400 * time.Millisecond)
		}
	}
	wg.Wait()
	closed := func(c *tls.Conn) {
		t.Helper()
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		n, err := c.Read(make([]byte, 1))
		if n != 0 || err == nil || os.IsTimeout(err) {
			t.Fatalf("expected closed tunnel, got %d bytes and %v", n, err)
		}
	}
	plan["chat"] = catalog.Result{Provider: "cloudflare"}
	apply()
	closed(chat)
	if err := exchange(videoPeer, video, 1, 500); err != nil {
		t.Fatal(err)
	}
	s.Stop()
	closed(video)
	start(t, o.h, "secure")
	if err := exchange(ai, aiPeer, 2, 501); err != nil {
		t.Fatal(err)
	}
	chat, chatPeer = o.pair(t, "gateway.discord.gg")
	if err := exchange(chat, chatPeer, 3, 502); err != nil {
		t.Fatal(err)
	}
	if err := o.h.Close(); err != nil {
		t.Fatal(err)
	}
	closed(ai)
	closed(chat)
}

func TestUpstreamProxyRejection(t *testing.T) {
	// ProxyFromEnvironment caches its first result for the process. Isolate
	// this loopback proxy from all other tests and from the user's settings.
	if os.Getenv("VOLNA_TEST_PROXY_CHILD") != "1" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestUpstreamProxyRejection$")
		cmd.Env = append(os.Environ(), "VOLNA_TEST_PROXY_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Proxy-Authenticate", "private challenge")
		http.Error(w, "private error", http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()
	for _, key := range []string{"HTTPS_PROXY", "https_proxy"} {
		t.Setenv(key, proxy.URL)
	}
	for _, key := range []string{"NO_PROXY", "no_proxy"} {
		t.Setenv(key, "")
	}
	u, err := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: "www.youtube.com:443"}})
	if err != nil || u == nil || u.String() != proxy.URL {
		t.Fatalf("test proxy not isolated: %v", err)
	}
	h, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	start(t, h, "local")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodConnect, "www.youtube.com:443", nil))
	if w.Code != 502 || w.Header().Get("X-Volna-Proxy-Status") != "407" || strings.Contains(fmt.Sprint(w.Header(), w.Body), "private") {
		t.Fatalf("unexpected rejection: %d %v %q", w.Code, w.Header(), w.Body)
	}
}
