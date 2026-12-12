package native

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestDNSOnlyScope(t *testing.T) {
	h := testHub(t, nil)
	var used string
	h.newDNSDialer = func(route dnsroute.Route) dialer {
		return testDial(func(context.Context, string) (net.Conn, error) {
			used = route.Primary
			return nil, errors.New("offline")
		})
	}
	plan := catalog.Plan{"ai": {Provider: "quad9"}, "dev": {Provider: "google"}}
	want := plan.Domains()
	if err := h.SetDNS(plan); err != nil {
		t.Fatal(err)
	}
	clear(plan)
	got := h.RoutedHosts()
	if h.Address() == "" || !slices.Equal(got, want) {
		t.Fatalf("routed domains = %v, want %v", got, want)
	}
	got[0] = "changed"
	if !slices.Equal(h.RoutedHosts(), want) {
		t.Fatal("RoutedHosts exposes mutable state")
	}
	if err := h.SetDNS(catalog.Plan{"ai": {Provider: "unknown"}}); err == nil || !slices.Equal(h.RoutedHosts(), want) {
		t.Fatal("invalid update replaced the active plan")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://"+h.Address()+"/volna.pac", nil))
	domains, _ := json.Marshal(want)
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), domains) || strings.Contains(w.Body.String(), "youtube.com") {
		t.Fatalf("unexpected DNS-only PAC: %s", w.Body)
	}
	for host, provider := range map[string]string{
		"chatgpt.com:443": "quad9", "api.OPENAI.com:443": "quad9", "github.com:443": "google",
		"youtube.com:443": "", "chatgpt.com:80": "", "nochatgpt.com:443": "",
		"chatgpt.com.example:443": "", "bad..chatgpt.com:443": "", "127.0.0.1:443": "",
	} {
		used = ""
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodConnect, host, nil))
		status := http.StatusBadGateway
		if provider == "" {
			status = http.StatusForbidden
		}
		if w.Code != status || used != provider {
			t.Errorf("%s: got HTTP %d and resolver %q, want %d and %q", host, w.Code, used, status, provider)
		}
	}
	if err := h.SetDNS(nil); err != nil || h.Address() != "" || len(h.RoutedHosts()) != 0 {
		t.Fatalf("disable DNS: %v", err)
	}
	h.Close()
	if err := h.SetDNS(catalog.Plan{"ai": {Provider: "google"}}); err == nil {
		t.Fatal("closed hub accepted DNS configuration")
	}
}

func TestDNSAndProfilePrecedence(t *testing.T) {
	h := testHub(t, nil)
	var used string
	dial := func(id string) dialer {
		return testDial(func(context.Context, string) (net.Conn, error) {
			used = id
			return nil, errors.New("offline")
		})
	}
	h.newDialer = func(bool) dialer { return dial("profile") }
	h.newDNSDialer = func(route dnsroute.Route) dialer { return dial(route.Primary) }
	reserve := func(host, provider string, split bool) context.Context {
		t.Helper()
		l, status := h.reserve(httptest.NewRequest(http.MethodConnect, host+":443", nil))
		if status != 0 {
			t.Fatalf("rejected %s: %d", host, status)
		}
		t.Cleanup(func() { h.release(l) })
		used = ""
		l.dial.Dial(l.ctx, host)
		if l.split != split || used != provider {
			t.Errorf("%s got provider %q, split %v", host, used, l.split)
		}
		return l.ctx
	}
	set := func(plan catalog.Plan) {
		t.Helper()
		if err := h.SetDNS(plan); err != nil {
			t.Fatal(err)
		}
	}
	plan := catalog.Plan{"ai": {Provider: "google"}, "video": {Provider: "quad9"}}
	set(plan)
	ai := reserve("chatgpt.com", "google", false)
	video := reserve("www.youtube.com", "quad9", false)
	s, err := h.Start(profiles.Selection{
		Profile: profiles.SmartBrowser, Services: []string{"youtube", "discord"},
		Routes: map[string]string{"youtube": "local", "discord": "direct"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if video.Err() == nil || ai.Err() != nil || !slices.Contains(h.DirectHosts(), "discord.com") {
		t.Fatal("profile start must affect only its routed domains")
	}
	video = reserve("i.ytimg.com", "quad9", true)
	plan["chat"] = catalog.Result{Provider: "cloudflare"}
	set(plan)
	if len(h.DirectHosts()) != 0 || ai.Err() != nil || video.Err() != nil {
		t.Fatal("DNS assignment did not override the direct domain cleanly")
	}
	chat := reserve("discord.com", "cloudflare", false)
	delete(plan, "video")
	set(plan)
	if video.Err() == nil || ai.Err() != nil || chat.Err() != nil {
		t.Fatal("removing one DNS category affected the wrong streams")
	}
	video = reserve("youtube.com", "profile", true)
	s.Stop()
	if video.Err() == nil || ai.Err() != nil || chat.Err() != nil || h.Address() == "" {
		t.Fatal("stopping the profile must preserve the DNS-only routes")
	}
	plan["ai"] = catalog.Result{Provider: "quad9"}
	set(plan)
	if ai.Err() == nil || chat.Err() != nil {
		t.Fatal("provider change did not cancel exactly the affected streams")
	}
	start(t, h, "local")
	set(nil)
	if chat.Err() == nil || h.Address() == "" || !slices.Contains(h.RoutedHosts(), "youtube.com") {
		t.Fatal("disabling DNS must preserve the active profile")
	}
}

// Capture a real ClientHello without opening a network connection.
type helloSink struct {
	net.Conn
	raw bytes.Buffer
}

func (c *helloSink) Write(data []byte) (int, error) { return c.raw.Write(data) }
func (*helloSink) Read([]byte) (int, error)         { return 0, io.EOF }

func TestDNSOnlyTLS(t *testing.T) {
	var sink helloSink
	client := tls.Client(&sink, &tls.Config{ServerName: "chatgpt.com"})
	if err := client.Handshake(); err == nil || sink.raw.Len() == 0 {
		t.Fatal("expected a captured ClientHello")
	}
	for _, name := range []string{"chatgpt.com", "different.chatgpt.com"} {
		var out bytes.Buffer
		err := forwardHello(bufio.NewReader(bytes.NewReader(sink.raw.Bytes())), &out, name, false)
		if name == "chatgpt.com" {
			if err != nil || !bytes.Equal(out.Bytes(), sink.raw.Bytes()) {
				t.Fatalf("DNS-only mode changed TLS bytes: %v", err)
			}
		} else if err == nil || out.Len() != 0 {
			t.Fatal("DNS-only mode accepted mismatched SNI")
		}
	}
}

func TestDNSBackupCacheAndActiveStreams(t *testing.T) {
	// Use real resolver instances as cache identities. No socket is opened.
	h := &Hub{
		newDNSDialer: providerDialer,
		active:       make(map[*lease]context.CancelFunc),
		slots:        make(chan struct{}, 1),
	}
	plan := catalog.Plan{
		"ai":   {Provider: "google", Backup: "quad9"},
		"chat": {Provider: "google", Backup: "quad9"},
		"dev":  {Provider: "google"},
	}
	apply := func() {
		t.Helper()
		if err := h.SetDNS(plan); err != nil {
			t.Fatal(err)
		}
	}
	cache := func(host, backup string) dialer {
		t.Helper()
		_, d := h.routes.lookup(host)
		key := dnsroute.Route{Primary: "google", Backup: backup}
		if d == nil || d != h.dnsDialers[key] {
			t.Fatalf("incorrect DNS route for %s", host)
		}
		return d
	}
	apply()
	original := cache("chatgpt.com", "quad9")
	manual := cache("github.com", "")
	if cache("gateway.discord.gg", "quad9") != original || original == manual {
		t.Fatal("only identical DNS pairs should share a resolver")
	}
	stream, status := h.reserve(httptest.NewRequest(http.MethodConnect, "chatgpt.com:443", nil))
	if status != 0 {
		t.Fatal(status)
	}
	defer h.release(stream)
	pac := bytes.Clone(h.routes.pac)
	if bytes.Contains(pac, []byte("quad9")) || bytes.Contains(pac, []byte(`"google"`)) {
		t.Fatal("DNS provider names leaked into PAC")
	}

	plan["ai"] = catalog.Result{Provider: "google", Backup: "quad9", Ms: 99}
	apply()
	if cache("chatgpt.com", "quad9") != original {
		t.Fatal("timing change lost the cache")
	}

	plan["ai"] = catalog.Result{Provider: "google", Backup: "cloudflare"}
	apply()
	changed := cache("chatgpt.com", "cloudflare")
	if changed == original || changed == manual || cache("discord.com", "quad9") != original || cache("github.com", "") != manual {
		t.Fatal("a backup change must isolate the affected cache")
	}
	if stream.ctx.Err() != nil || !bytes.Equal(h.routes.pac, pac) {
		t.Fatal("backup-only change disrupted the tunnel or changed PAC")
	}
	for _, bad := range []string{"auto", "google", "unknown"} {
		plan["ai"] = catalog.Result{Provider: "google", Backup: bad}
		if h.SetDNS(plan) == nil || cache("chatgpt.com", "cloudflare") != changed {
			t.Errorf("invalid backup %q replaced the active route", bad)
		}
	}

	plan["ai"] = catalog.Result{Provider: "google"}
	apply()
	if cache("chatgpt.com", "") != manual || len(h.dnsDialers) != 2 || stream.ctx.Err() != nil {
		t.Fatal("manual selection retained a stale backup or cancelled an active stream")
	}
	if err := h.SetDNS(nil); err != nil || len(h.dnsDialers) != 0 || stream.ctx.Err() == nil {
		t.Fatalf("failed to remove DNS plan: %v", err)
	}
}
