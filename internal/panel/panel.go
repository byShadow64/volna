// Package panel speaks UTF-8 JSON Lines over the desktop process's pipes.
// The core never accepts control commands over a network socket.
package panel

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/byShadow64/volna/internal/app"
	"github.com/byShadow64/volna/internal/browser"
	"github.com/byShadow64/volna/internal/bundle"
	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/profiles"
)

type Panel struct {
	english    bool
	Controller *app.Controller
	Address    func() string
	Version    string
	Initial    profiles.Selection
}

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

type response struct {
	State view   `json:"state"`
	Error string `json:"error"`
}

type farewell struct {
	Quit  bool   `json:"quit"`
	Error string `json:"error,omitempty"`
}

// Serve owns the controller and local proxy until quit, EOF or a pipe error.
// Acknowledge quit only after all profile and DNS cleanup has finished.
func (p *Panel) Serve(in io.Reader, out io.Writer, closeProxy func() error) error {
	enc := json.NewEncoder(out)
	quit, err := p.read(in, enc)
	err = errors.Join(err, p.Controller.Close(), closeProxy())
	if !quit {
		return err
	}
	ack := farewell{Quit: true}
	if err != nil {
		ack.Error = err.Error()
		if p.english {
			ack.Error = English(ack.Error)
		}
	}
	return errors.Join(err, enc.Encode(ack))
}

const maxCommand = 1024

func (p *Panel) read(in io.Reader, enc *json.Encoder) (bool, error) {
	// Allow a UTF-8 byte order mark on the first line and Windows CRLF.
	reader := bufio.NewReaderSize(in, maxCommand+5)
	for first := true; ; first = false {
		line, err := reader.ReadSlice('\n')
		if err == io.EOF && len(line) == 0 {
			return false, nil
		}
		if err == bufio.ErrBufferFull {
			// Drain only the oversized record. Preserve framing for the next command.
			for err == bufio.ErrBufferFull {
				_, err = reader.ReadSlice('\n')
			}
			line = nil
		}
		if err != nil && err != io.EOF {
			return false, err
		}
		line = bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
		if first {
			line = bytes.TrimPrefix(line, []byte("\xef\xbb\xbf"))
		}
		req, problem := decode(line)
		if problem == nil {
			if req.Action == "quit" {
				return true, nil
			}
			problem = p.action(req)
		}
		resp := response{State: p.view()}
		if problem != nil {
			resp.Error = problem.Error()
		}
		if p.english {
			resp.localize()
		}
		if err := enc.Encode(resp); err != nil {
			return false, err
		}
	}
}

func decode(line []byte) (app.Request, error) {
	var req app.Request
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if len(line) > maxCommand || !utf8.Valid(line) || dec.Decode(&req) != nil || req.Action == "" ||
		dec.Decode(new(any)) != io.EOF || !uniqueKeys(json.NewDecoder(bytes.NewReader(line))) {
		return app.Request{}, errors.New("Неверный формат команды")
	}
	return req, nil
}

// A struct decoder silently overwrites duplicate fields and merges repeated
// maps. Check the already validated record before dispatching any command,
// including quit. Compare decoded keys using the decoder's case folding.
func uniqueKeys(dec *json.Decoder) bool {
	token, err := dec.Token()
	if err != nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := make(map[string]bool)
		for dec.More() {
			key, err := dec.Token()
			name, ok := key.(string)
			name = strings.ToUpper(name)
			if err != nil || !ok || seen[name] || !uniqueKeys(dec) {
				return false
			}
			seen[name] = true
		}
	case json.Delim('['):
		for dec.More() {
			if !uniqueKeys(dec) {
				return false
			}
		}
	default:
		return true
	}
	_, err = dec.Token()
	return err == nil
}

func (p *Panel) action(req app.Request) error {
	switch req.Action {
	case "state", "state-en", "state-ru":
		if req.Action != "state" {
			p.english = req.Action == "state-en"
		}
		return nil
	case "open":
		// Browser destinations come only from the active, validated profile.
		v := p.view()
		if v.PAC == "" {
			return errors.New("Сначала запустите встроенный профиль или включите DNS в браузере")
		}
		if v.Active == nil || !profiles.Native(v.Active.Profile) {
			return browser.OpenWindow(v.PAC)
		}
		return browser.OpenServices(v.PAC, v.Active.Services)
	default:
		return p.Controller.Start(req)
	}
}
