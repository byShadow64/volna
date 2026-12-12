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
	"github.com/byShadow64/volna/internal/dnsroute"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestAIProviderRoutingAndDNS(t *testing.T) {
	h := testHub(t, nil)
	var called string
	created := map[string]int{}
	dial := func(id string) dialer {
		created[id]++
		return testDial(func(context.Context, string) (net.Conn, error) {
			called = id
			return nil, errors.New("offline")
		})
	}
	h.newDialer = func(secure bool) dialer {
		if secure {
			return dial("secure")
		}
		return dial("local")
	}
	h.newDNSDialer = func(route dnsroute.Route) dialer { return dial(route.Primary) }
	sel := profiles.Selection{Profile: profiles.SmartBrowser, Services: []string{"ai"}, Routes: map[string]string{
		"ai": "direct", "ai-claude": "secure", "ai-gemini": "local", "ai-perplexity": "secure",
	}}
	if !sel.Routed("ai") || !sel.HasRoute("secure") || !sel.HasRoute("local") || !sel.HasRoute("direct") {
		t.Fatal("provider overrides were not recognized", sel)
	}
	session, err := h.Start(sel)
	if err != nil {
		t.Fatal(err)
	}
	clear(sel.Routes) // The active routing table must be a snapshot.
	if !maps.Equal(created, map[string]int{"secure": 1, "local": 1}) {
		t.Fatalf("expected one resolver per effective mode, got %v", created)
	}
	check := func(host, mode string, split bool) {
		t.Helper()
		l, status := h.reserve(httptest.NewRequest(http.MethodConnect, host+":443", nil))
		if l != nil {
			defer h.release(l)
		}
		if mode == "direct" {
			if status != http.StatusForbidden || l != nil {
				t.Errorf("accepted CONNECT for %s", host)
			}
			return
		}
		if status != 0 || l == nil {
			t.Fatalf("rejected CONNECT for %s: %d", host, status)
		}
		called = ""
		l.dial.Dial(l.ctx, host)
		if called != mode || l.split != split {
			t.Errorf("%s used %q, split=%t, want %q, split=%t", host, called, l.split, mode, split)
		}
	}
	checkPAC := func(wantRouted, wantDirect []string) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://"+h.Address()+"/volna.pac", nil))
		routed, _ := json.Marshal(wantRouted)
		direct, _ := json.Marshal(wantDirect)
		if w.Code != 200 || !slices.Equal(h.RoutedHosts(), wantRouted) || !slices.Equal(h.DirectHosts(), wantDirect) ||
			!strings.Contains(w.Body.String(), "var domains="+string(routed)+", direct="+string(direct)+";") {
			t.Fatalf("inconsistent PAC and active host lists: %s", w.Body)
		}
	}
	routed := []string{"claude.ai", "anthropic.com", "gemini.google.com", "perplexity.ai"}
	direct := []string{"chatgpt.com", "openai.com", "oaistatic.com", "oaiusercontent.com", "aistudio.google.com", "generativelanguage.googleapis.com"}
	checkPAC(routed, direct)
	for _, host := range direct {
		check(host, "direct", false)
	}
	check("api.openai.com", "direct", false)
	check("claude.ai", "secure", true)
	check("api.anthropic.com", "secure", true)
	check("gemini.google.com", "local", true)
	check("www.perplexity.ai", "secure", true)

	plan := catalog.Plan{"ai": {Provider: "quad9"}}
	if err := h.SetDNS(plan); err != nil {
		t.Fatal(err)
	}
	checkPAC(slices.Concat(routed, direct), []string{})
	for _, host := range direct {
		check(host, "quad9", false)
	}
	for _, host := range routed {
		check(host, "quad9", true)
	}
	for _, host := range []string{"google.com", "googleapis.com", "accounts.google.com", "other.googleapis.com",
		"gemini.google.com.invalid", "notclaude.ai", "youtube.com", "discord.com"} {
		check(host, "direct", false)
	}
	if err := h.SetDNS(nil); err != nil {
		t.Fatal(err)
	}
	checkPAC(routed, direct)
	check("aistudio.google.com", "direct", false)
	check("claude.ai", "secure", true)
	if err := session.Stop(); err != nil || len(h.DirectHosts()) != 0 || len(h.RoutedHosts()) != 0 {
		t.Fatal("provider overrides survived stop", err)
	}
}

func TestAIStudioOverride(t *testing.T) {
	h := testHub(t, nil)
	s := profiles.Selection{Profile: profiles.SmartBrowser, Services: []string{"ai"},
		Routes: map[string]string{"ai": "direct", "ai-studio": "split"}}
	if _, err := h.Start(s); err == nil || h.Address() != "" {
		t.Fatal("accepted a system-only override")
	}
	s.Routes["ai-studio"] = "secure"
	if _, err := h.Start(s); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.RoutedHosts(), []string{"aistudio.google.com", "generativelanguage.googleapis.com"}) ||
		!slices.Contains(h.DirectHosts(), "gemini.google.com") || !s.HasRoute("secure") || s.HasRoute("local") {
		t.Fatal("studio API escaped the studio override", h.RoutedHosts(), h.DirectHosts())
	}
}
