package native

import (
	"strings"
	"testing"

	"github.com/byShadow64/volna/internal/profiles"
)

func TestSitePACAndProxyScope(t *testing.T) {
	h, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	s := profiles.Selection{Profile: profiles.SmartBrowser, Services: []string{"site:example.org", "site:google.com", "gemini"}, Routes: map[string]string{"site:example.org": "local", "site:google.com": "direct", "gemini": "local"}}
	if _, err := h.Start(s); err != nil {
		t.Fatal(err)
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for host, want := range map[string]bool{"example.org": true, "www.example.org": false, "google.com": false, "accounts.google.com": false, "gemini.google.com": true, "www.gemini.google.com": true} {
		if _, dial := h.routes.lookup(host); (dial != nil) != want {
			t.Errorf("host %s expected routed = %v", host, want)
		}
	}
	pac := string(h.routes.pac)
	for _, token := range []string{`"example.org":true`, `"google.com":true`, `direct=["google.com"]`, `!exact[list[i]]`} {
		if !strings.Contains(pac, token) {
			t.Fatalf("missing %s in %s", token, pac)
		}
	}
}
