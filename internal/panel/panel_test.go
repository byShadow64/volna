package panel

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/app"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

type fakeProcess chan struct{}

func (p fakeProcess) Done() <-chan struct{} { return p }
func (p fakeProcess) Err() error            { return nil }
func (p fakeProcess) Stop() error           { close(p); return nil }

func testPanel(t *testing.T) *Panel {
	t.Helper()
	c := app.New(app.System{
		Ready: func() bool { return false },
		Launch: func(context.Context, profiles.Selection) (app.Process, error) {
			return make(fakeProcess), nil
		},
		Probe: func(context.Context, []string, int) probe.Report {
			return probe.Report{Passed: 1, Total: 1, MedianMs: 42, Results: []probe.Result{
				{Service: "discord", Host: "discord.com", OK: true, Ms: 42},
			}}
		},
	})
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	return &Panel{
		Controller: c, Host: "127.0.0.1:41234", Token: Token(), Version: "test",
		Address: func() string { return "127.0.0.1:49000" },
		Initial: profiles.Selection{Profile: "local", Services: []string{"discord"}},
		Quit:    func() { t.Error("unexpected quit") },
	}
}

func request(p *Panel, method, path, body string) *http.Request {
	r := httptest.NewRequest(method, "http://"+p.Host+path, strings.NewReader(body))
	r.Header.Set("Origin", "http://"+p.Host)
	r.Header.Set("X-Volna-Token", p.Token)
	r.Header.Set("Content-Type", "application/json")
	return r
}

func serve(t *testing.T, p *Panel, r *http.Request, status int) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: got %d, want %d, body %s", r.Method, r.URL.Path, w.Code, status, w.Body)
	}
	h := w.Header()
	if h.Get("Cache-Control") != "no-store" || h.Get("Referrer-Policy") != "no-referrer" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" ||
		!strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") || h.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("unsafe headers: %v", h)
	}
	if p.Token != "" && strings.Contains(w.Body.String(), p.Token) {
		t.Error("session token in response body")
	}
	return w
}

func TestSessionURL(t *testing.T) {
	p := testPanel(t)
	u, err := url.Parse(p.URL())
	if err != nil || u.Scheme != "http" || u.Host != p.Host || u.RequestURI() != "/" || u.Fragment != p.Token {
		t.Fatal("expected session token only in fragment")
	}
	if key, err := hex.DecodeString(p.Token); err != nil || len(key) != 32 || p.Token == Token() {
		t.Fatal("invalid session token")
	}
}

func TestAccessControls(t *testing.T) {
	p := testPanel(t)
	for _, tc := range []struct {
		name   string
		mutate func(*http.Request)
	}{
		{"wrong host", func(r *http.Request) { r.Host = "attacker.invalid" }},
		{"wrong port", func(r *http.Request) { r.Host = "127.0.0.1:41235" }},
		{"cross origin", func(r *http.Request) { r.Header.Set("Origin", "https://attacker.invalid") }},
		{"null origin", func(r *http.Request) { r.Header.Set("Origin", "null") }},
		{"missing token", func(r *http.Request) { r.Header.Del("X-Volna-Token") }},
		{"invalid token", func(r *http.Request) { r.Header.Set("X-Volna-Token", Token()) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, r := range []*http.Request{
				request(p, "GET", "/api/state", ""),
				request(p, "POST", "/api/action", `{"action":"quit"}`),
			} {
				tc.mutate(r)
				serve(t, p, r, 403)
			}
		})
	}
	for _, header := range []string{"Origin", "Content-Type"} {
		r := request(p, "POST", "/api/action", `{"action":"quit"}`)
		r.Header.Del(header)
		serve(t, p, r, 403)
	}
	r := request(p, "POST", "/api/action", `{"action":"quit"}`)
	r.Header.Set("Content-Type", "text/plain")
	serve(t, p, r, 403)
	r = httptest.NewRequest("GET", "http://"+p.Host+"/api/state?token="+p.Token, nil)
	serve(t, p, r, 403)
	p.Token = ""
	serve(t, p, request(p, "GET", "/api/state", ""), 403)
}

func TestRoutes(t *testing.T) {
	p := testPanel(t)
	for path, mime := range map[string]string{"/": "text/html; charset=utf-8", "/volna.svg": "image/svg+xml"} {
		r := httptest.NewRequest("GET", "http://"+p.Host+path, nil)
		if w := serve(t, p, r, 200); w.Header().Get("Content-Type") != mime || w.Body.Len() == 0 {
			t.Errorf("missing embedded asset or wrong MIME type for %s", path)
		}
	}
	for _, path := range []string{"/api/unknown", "/api/action", "/../panel.go", "/ui/volna.svg", "/volna.pac"} {
		serve(t, p, request(p, "GET", path, ""), 404)
	}
	serve(t, p, request(p, "POST", "/api/state", ""), 404)
	serve(t, p, request(p, "POST", "/volna.svg", ""), 404)
}

func TestMalformedAndRejectedCommands(t *testing.T) {
	p := testPanel(t)
	for _, body := range []string{
		"", `{`, `[]`, `{"action":1}`, `{"action":"quit","unknown":true}`,
		`{"action":"quit"}{}`, `{"action":"quit"}x`, `{"action":"quit"}` + strings.Repeat(" ", 1024),
	} {
		serve(t, p, request(p, "POST", "/api/action", body), 400)
	}
	for _, body := range []string{
		`{"action":"unknown"}`, `{"action":"open"}`, `{"action":"install"}`,
		`{"action":"start","profile":"local","services":["example.invalid"]}`,
		`{"action":"start","profile":"unlisted","services":["discord"]}`,
		`{"action":"start","profile":"split","services":["discord"]}`,
	} {
		serve(t, p, request(p, "POST", "/api/action", body), 409)
	}
	if s := p.Controller.Snapshot(); s.Busy != "" || s.Active != nil {
		t.Fatalf("rejected action affected the controller: %+v", s)
	}
}

func state(t *testing.T, p *Panel) view {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		r := request(p, "GET", "/api/state", "")
		r.Header.Del("Origin") // same-origin GET may omit Origin
		w := serve(t, p, r, 200)
		var v view
		if w.Header().Get("Content-Type") != "application/json" || json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatalf("malformed state: %s", w.Body)
		}
		if v.Busy == "" {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("still busy: %s", v.Busy)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestPanelSession(t *testing.T) {
	p := testPanel(t)
	if v := state(t, p); v.Version != p.Version || v.Initial.Profile != "local" || len(v.Native) == 0 || len(v.System) == 0 || v.PAC != "" {
		t.Fatalf("initial view: %+v", v)
	}
	serve(t, p, request(p, "POST", "/api/action", `{"action":"start","profile":"local","services":["discord"]}`), 200)
	if v := state(t, p); v.Active == nil || v.Active.Profile != "local" || v.PAC != "http://"+p.Address()+"/volna.pac" || v.Error != "" {
		t.Fatalf("start: %+v", v)
	}
	serve(t, p, request(p, "POST", "/api/action", `{"action":"check","profile":"local","services":["discord"]}`), 200)
	if v := state(t, p); len(v.Measurements) != 1 || v.Measurements[0].Profile != "local" || v.Measurements[0].MedianMs != 42 {
		t.Fatalf("check: %+v", v)
	}
	serve(t, p, request(p, "POST", "/api/action", `{"action":"stop"}`), 200)
	if v := state(t, p); v.Active != nil || v.PAC != "" || v.Error != "" {
		t.Fatalf("stop: %+v", v)
	}
	quit := false
	p.Quit = func() { quit = true }
	serve(t, p, request(p, "POST", "/api/action", `{"action":"quit"}`), 204)
	if !quit {
		t.Fatal("quit did not reach application")
	}
}
