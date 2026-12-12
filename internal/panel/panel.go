// Package panel serves a local, token-protected browser control surface.
package panel

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"runtime"
	"strings"

	"github.com/byShadow64/volna/internal/app"
	"github.com/byShadow64/volna/internal/browser"
	"github.com/byShadow64/volna/internal/bundle"
	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/profiles"
)

//go:embed ui/*
var ui embed.FS

type Panel struct {
	Controller           *app.Controller
	Address              func() string
	Host, Token, Version string
	Initial              profiles.Selection
	Quit                 func()
}

func Token() string {
	var b [32]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (p *Panel) URL() string { return "http://" + p.Host + "/#" + p.Token }

type view struct {
	Categories []catalog.Category `json:"categories"`
	app.State
	Version        string `json:"version"`
	Windows        bool   `json:"windows"`
	PAC            string `json:"pac"`
	Engine         string `json:"engine"`
	Native, System []profiles.Option
	Initial        profiles.Selection
}

func (p *Panel) view() view {
	state := p.Controller.Snapshot()
	v := view{Categories: catalog.Categories, State: state, Version: p.Version, Windows: runtime.GOOS == "windows", Engine: bundle.Version,
		Native: profiles.BrowserOptions, System: profiles.Options, Initial: p.Initial}
	if addr := p.Address(); addr != "" && state.Busy == "" && (state.Scope == "browser" || (state.Active != nil && profiles.Native(state.Active.Profile))) {
		v.PAC = "http://" + addr + "/volna.pac"
	}
	return v
}

func (p *Panel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cache-Control", "no-store")
	if r.Host != p.Host || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+p.Host) {
		http.Error(w, "forbidden", 403)
		return
	}
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/") {
		if p.Token == "" || subtle.ConstantTimeCompare([]byte(p.Token), []byte(r.Header.Get("X-Volna-Token"))) != 1 {
			http.Error(w, "forbidden", 403)
			return
		}
		switch {
		case path == "/api/state" && r.Method == "GET":
		case path == "/api/action" && r.Method == "POST":
			if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Origin") != "http://"+p.Host {
				http.Error(w, "forbidden", 403)
				return
			}
			var req app.Request
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
			dec.DisallowUnknownFields()
			if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
				http.Error(w, "Неверный формат команды", 400)
				return
			}
			if req.Action == "quit" {
				w.WriteHeader(http.StatusNoContent)
				p.Quit()
				return
			}
			if err := p.action(req); err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(p.view())
		return
	}
	if r.Method != "GET" {
		http.NotFound(w, r)
		return
	}
	mime := map[string]string{"/": "text/html; charset=utf-8", "/app.css": "text/css; charset=utf-8", "/app.js": "text/javascript; charset=utf-8", "/volna.svg": "image/svg+xml"}[path]
	if mime == "" {
		http.NotFound(w, r)
		return
	}
	if path == "/" {
		path = "/index.html"
	}
	data, err := ui.ReadFile("ui" + path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Write(data)
}

func (p *Panel) action(req app.Request) error {
	if req.Action == "open" {
		v := p.view()
		if v.PAC == "" {
			return errors.New("Сначала запустите встроенный профиль")
		}
		if v.Active == nil || !profiles.Native(v.Active.Profile) {
			return browser.OpenWindow(v.PAC)
		}
		return browser.OpenServices(v.PAC, v.Active.Services)
	}
	return p.Controller.Start(req)
}
