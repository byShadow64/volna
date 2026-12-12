package native

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestAIListener(t *testing.T) {
	h, err := ListenAI()
	if err != nil {
		// A real local app can already own this address. Never displace it.
		socket, bindErr := net.Listen("tcp4", "127.0.0.1:19088")
		if bindErr != nil {
			t.Skip("fixed port unavailable", bindErr)
		}
		socket.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	if h.Address() != "" {
		t.Fatal("inactive AI listener published its address")
	}
	if second, err := ListenAI(); err == nil {
		second.Close()
		t.Fatal("another listener shared the fixed port or picked an alternate")
	}
	session, err := h.StartAI(map[string]string{"chatgpt.com": "tcp4"})
	if err != nil || h.Address() != "127.0.0.1:19088" {
		t.Fatal(h.Address(), err)
	}
	if !slices.Equal(h.RoutedHosts(), []string{"chatgpt.com", "openai.com", "oaistatic.com", "oaiusercontent.com"}) {
		t.Fatal("ChatGPT activated other groups", h.RoutedHosts())
	}
	session.Stop()
	if h.Address() != "" {
		t.Fatal("stale address after stop")
	}
}

func TestAIFamilyRoutes(t *testing.T) {
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	created := map[string]int{}
	var called string
	h := serve(socket, func(ipv6 bool) dialer {
		family := "tcp4"
		if ipv6 {
			family = "tcp6"
		}
		created[family]++
		return testDial(func(context.Context, string) (net.Conn, error) {
			called = family
			return nil, errors.New("offline")
		})
	})
	t.Cleanup(func() { h.Close() })
	for _, invalid := range []map[string]string{
		nil, {}, {"chatgpt.com": "tcp"}, {"chatgpt.com": "secure"}, {"ChatGPT.com": "tcp4"},
		{"api.openai.com": "tcp6"}, {"claude.ai.": "tcp4"}, {"perplexity.ai": "tcp6"},
		{"google.com": "tcp4"}, {"chatgpt.com": "tcp4", "youtube.com": "tcp6"},
	} {
		if _, err := h.StartAI(invalid); err == nil || h.Address() != "" {
			t.Fatal("accepted invalid mapping", invalid)
		}
	}
	families := map[string]string{"chatgpt.com": "tcp4", "claude.ai": "tcp6", "aistudio.google.com": "tcp4", "www.perplexity.ai": "tcp6"}
	ordinary := testHub(t, nil)
	if _, err := ordinary.StartAI(families); err == nil {
		t.Fatal("regular hub accepted a direct AI session")
	}
	if _, err := h.Start(profiles.Selection{Profile: "local", Services: []string{"ai"}}); err == nil {
		t.Fatal("AI hub accepted ordinary presets")
	}
	if err := h.SetDNS(catalog.Plan{"ai": {Provider: "google"}}); err == nil {
		t.Fatal("AI hub accepted DoH")
	}
	session, err := h.StartAI(families)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.StartAI(families); err == nil {
		t.Fatal("two simultaneous AI sessions")
	}
	clear(families)
	if !maps.Equal(created, map[string]int{"tcp4": 1, "tcp6": 1}) {
		t.Fatal("resolver creation", created)
	}
	want := []string{"chatgpt.com", "openai.com", "oaistatic.com", "oaiusercontent.com", "aistudio.google.com", "generativelanguage.googleapis.com", "claude.ai", "anthropic.com", "perplexity.ai"}
	domains, _ := json.Marshal(want)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://"+h.Address()+"/volna.pac", nil))
	if w.Code != 200 || !slices.Equal(h.RoutedHosts(), want) || !strings.Contains(w.Body.String(), "var domains="+string(domains)+", direct=[];") {
		t.Fatal(w.Code, w.Body.String())
	}
	reserve := func(host string, want int) *lease {
		t.Helper()
		l, status := h.reserve(httptest.NewRequest(http.MethodConnect, host, nil))
		if l != nil {
			t.Cleanup(func() { h.release(l) })
		}
		if status != want {
			t.Fatal(host, status)
		}
		return l
	}
	for _, host := range []string{"gemini.google.com:443", "notchatgpt.com:443", "google.com:443", "accounts.google.com:443", "other.googleapis.com:443", "chatgpt.com:80", "127.0.0.1:443", "discord.com:443"} {
		reserve(host, http.StatusForbidden)
	}
	var leases []*lease
	for host, family := range map[string]string{
		"api.openai.com": "tcp4", "chatgpt.com": "tcp4", "aistudio.google.com": "tcp4", "generativelanguage.googleapis.com": "tcp4",
		"claude.ai": "tcp6", "api.anthropic.com": "tcp6", "www.perplexity.ai": "tcp6",
	} {
		l := reserve(host+":443", 0)
		leases = append(leases, l)
		called = ""
		l.dial.Dial(l.ctx, host)
		if called != family || l.split || l.provider != "" {
			t.Errorf("wrong route %s %s %+v", host, called, l.policy)
		}
	}
	session.Stop()
	for _, l := range leases {
		if l.ctx.Err() == nil {
			t.Errorf("AI stream survived stop for %s", l.host)
		}
	}
	if _, err := h.StartAI(map[string]string{"gemini.google.com": "tcp6"}); err != nil || !slices.Equal(h.RoutedHosts(), []string{"gemini.google.com"}) {
		t.Fatal("new AI session inherited old routes", h.RoutedHosts(), err)
	}
}

// A recheck can close a newly started hub before Serve registers the socket.
// The next attempt must be able to bind the same PAC port immediately.
func TestCloseReturnsListener(t *testing.T) {
	for range 10 {
		socket, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		h := serve(socket, nil)
		if err := h.Close(); err != nil {
			t.Fatal(err)
		}
		next, err := net.Listen("tcp4", h.addr)
		if err != nil {
			t.Fatalf("listener still bound after Close: %v", err)
		}
		next.Close()
	}
}
