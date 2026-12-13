package panel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/byShadow64/volna/internal/app"
	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

type fakeProcess chan struct{}

func (p fakeProcess) Done() <-chan struct{} { return p }
func (p fakeProcess) Err() error            { return nil }
func (p fakeProcess) Stop() error           { close(p); return nil }

func testPanel(off func() error) *Panel {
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
		SelectDNS: func(context.Context, map[string]string) (catalog.Plan, error) {
			return catalog.Plan{"ai": {Provider: "google", Total: 2, Passed: 2}}, nil
		},
		EnableDNS: func(catalog.Plan, string) (func() error, error) { return off, nil },
	})
	return &Panel{
		Controller: c, Version: "test",
		Address: func() string { return "127.0.0.1:49000" },
		Initial: profiles.Selection{Profile: "local", Services: []string{"discord"}},
	}
}

const (
	snapshot = `{"action":"state"}`
	quit     = `{"action":"quit"}`
	start    = `{"action":"start","profile":"local","services":["discord"]}`
	dns      = `{"action":"dns","scope":"browser","dns":{"ai":"google"}}`
)

func TestStrictFramingAndStateContract(t *testing.T) {
	bad := []string{
		"", "null", "{", "[]", `{"action":1}`, `{"action":"quit","unknown":true}`,
		quit + "{}", quit + "x", "\xef\xbb\xbf" + quit, "{\"action\":\"\xff\"}",
		quit + strings.Repeat(" ", maxCommand+1-len(quit)),
		quit + strings.Repeat(" ", maxCommand*64),
		`{"action":"unknown"}`, `{"action":"install"}`, `{"action":"open"}`,
		`{"action":"state","action":"quit"}`,
		`{"action":"stop","Action":"state"}`,
		`{"action":"state","\u0061ction":"state"}`,
		`{"action":"state","dns":{"video":"auto","video":"google"}}`,
		`{"action":"state","routes":{"ai":"direct","ai":"local"}}`,
		`{"action":"state","routes":{"ai":"direct"},"routes":{"ai-studio":"secure"}}`,
		`{"action":"open","url":"https://example.invalid/"}`,
		`{"action":"start","profile":"local","services":["example.invalid"]}`,
		`{"action":"start","profile":"unlisted","services":["discord"]}`,
		`{"action":"start","profile":"split","services":["discord"]}`,
	}
	first := "\xef\xbb\xbf" + snapshot + strings.Repeat(" ", maxCommand-len(snapshot))
	requests := append([]string{first}, bad...)
	requests = append(requests, snapshot, quit, start)
	var out bytes.Buffer
	p := testPanel(nil)
	closed := 0
	if err := p.Serve(strings.NewReader(strings.Join(requests, "\r\n")), &out, func() error { closed++; return nil }); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != len(bad)+3 || closed != 1 || lines[len(lines)-1] != `{"quit":true}` {
		t.Fatalf("%d responses, %d cleanups, final line %q", len(lines), closed, lines[len(lines)-1])
	}
	for i, line := range lines[:len(lines)-1] {
		var got struct {
			State map[string]json.RawMessage `json:"state"`
			Error *string                    `json:"error"`
		}
		if !utf8.ValidString(line) || json.Unmarshal([]byte(line), &got) != nil || got.Error == nil {
			t.Fatalf("malformed response %d: %s", i, line)
		}
		if (*got.Error != "") != (i > 0 && i <= len(bad)) {
			t.Errorf("response %d error %q", i, *got.Error)
		}
		for _, key := range []string{"version", "engine", "windows", "categories", "Native", "System", "Initial", "active", "busy", "error", "pac", "dns", "measurements"} {
			if _, ok := got.State[key]; !ok {
				t.Errorf("response %d missing %q", i, key)
			}
		}
		if string(got.State["active"]) != "null" || string(got.State["pac"]) != `""` {
			t.Errorf("invalid action changed state at line %d", i)
		}
	}
}

// Exchange complete lines over actual pipes so a missing flush or unsolicited
// response cannot be hidden by buffering the entire session until EOF.
func TestProtocolLifecycle(t *testing.T) {
	for _, test := range []string{"quit", "eof", "cleanup failure"} {
		t.Run(test, func(t *testing.T) {
			input, send := io.Pipe()
			receive, output := io.Pipe()
			defer send.Close()
			defer receive.Close()
			var events []string
			failure := errors.New("не удалось снять правила DNS")
			p := testPanel(func() error {
				events = append(events, "dns")
				if test == "cleanup failure" {
					return failure
				}
				return nil
			})
			done := make(chan error, 1)
			go func() {
				err := p.Serve(input, output, func() error {
					if p.Controller.Snapshot().Active != nil {
						return errors.New("profile still active")
					}
					events = append(events, "proxy")
					return nil
				})
				input.Close()
				output.Close()
				done <- err
			}()
			reader := bufio.NewReader(receive)
			exchange := func(request string) string {
				t.Helper()
				if _, err := io.WriteString(send, request+"\n"); err != nil {
					t.Fatal(err)
				}
				line, err := reader.ReadString('\n')
				if err != nil {
					t.Fatal(err)
				}
				return line
			}
			command := func(request string) view {
				t.Helper()
				deadline := time.Now().Add(2 * time.Second)
				for {
					var reply response
					line := exchange(request)
					if json.Unmarshal([]byte(line), &reply) != nil || reply.Error != "" || reply.State.Error != "" {
						t.Fatalf("request %q: %s", request, line)
					}
					if reply.State.Busy == "" {
						return reply.State
					}
					if time.Now().After(deadline) {
						t.Fatal("command stalled")
					}
					request = snapshot
					time.Sleep(time.Millisecond)
				}
			}
			if v := command(snapshot); v.Initial.Profile != "local" || v.Version != "test" || v.PAC != "" {
				t.Fatal(v)
			}
			if v := command(start); v.Active == nil || v.PAC != "http://"+p.Address()+"/volna.pac" {
				t.Fatal(v)
			}
			if v := command(`{"action":"check","profile":"local","services":["discord"]}`); len(v.Measurements) != 1 || v.Measurements[0].MedianMs != 42 {
				t.Fatal(v)
			}
			if v := command(`{"action":"stop"}`); v.Active != nil || v.PAC != "" {
				t.Fatal(v)
			}
			if v := command(dns); v.Active != nil || v.Scope != "browser" || v.PAC == "" {
				t.Fatal(v)
			}
			command(start)
			if test == "eof" {
				send.Close()
			} else {
				var ack farewell
				line := exchange(quit)
				if json.Unmarshal([]byte(line), &ack) != nil || !ack.Quit || (ack.Error == failure.Error()) != (test == "cleanup failure") {
					t.Fatalf("quit response: %s", line)
				}
			}
			if rest, err := io.ReadAll(reader); err != nil || len(rest) != 0 {
				t.Fatalf("trailing data %q, err %v", rest, err)
			}
			if err := <-done; errors.Is(err, failure) != (test == "cleanup failure") || (err != nil && !errors.Is(err, failure)) {
				t.Fatalf("serve error %v", err)
			}
			if strings.Join(events, ",") != "dns,proxy" {
				t.Fatal(events)
			}
		})
	}
}

type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func (brokenPipe) Read([]byte) (int, error)  { return 0, io.ErrClosedPipe }

func TestPipeErrorAlwaysCloses(t *testing.T) {
	for _, stream := range []struct {
		in  io.Reader
		out io.Writer
	}{
		{strings.NewReader(snapshot + "\n"), brokenPipe{}},
		{brokenPipe{}, io.Discard},
	} {
		p := testPanel(nil)
		closed := false
		err := p.Serve(stream.in, stream.out, func() error { closed = true; return nil })
		if !errors.Is(err, io.ErrClosedPipe) || !closed || p.Controller.Start(app.Request{Action: "stop"}) == nil {
			t.Fatalf("missing cleanup: closed=%v, error %v", closed, err)
		}
	}
}

func TestValidateSiteIsReadOnly(t *testing.T) {
	p := testPanel(nil)
	for _, tc := range []struct {
		services []string
		ok       bool
	}{
		{[]string{"site:example.org"}, true},
		{[]string{"site:localhost"}, false},
		{[]string{"site:youtube.com"}, false},
		{[]string{"site:github.io"}, false},
		{[]string{"site:example.org", "site:example.com"}, false},
		{nil, false},
	} {
		err := p.action(app.Request{Action: "validate-site", Selection: profiles.Selection{Services: tc.services}})
		s := p.Controller.Snapshot()
		if (err == nil) != tc.ok || s.Active != nil || s.Busy != "" || s.Error != "" {
			t.Errorf("%v: %v, %+v", tc.services, err, s)
		}
	}
}

func TestRestartChoiceDoesNotActivate(t *testing.T) {
	p := testPanel(nil)
	defer p.Controller.Close()
	r := app.Request{Action: "validate-selection", Selection: profiles.Selection{
		Profile: "smart-system", Services: []string{"youtube", "discord"},
		Routes: map[string]string{"youtube": "split", "discord": "direct"},
	}}
	if err := p.action(r); err != nil {
		t.Fatal(err)
	}
	r.Routes["youtube"] = "unknown"
	if err := p.action(r); err == nil {
		t.Fatal("accepted obsolete route")
	}
	if v := p.view(); v.Active != nil || v.Busy != "" || v.PAC != "" || v.DNS != nil {
		t.Fatal("selection validation changed the connection")
	}
}

func TestOpenRevalidatesLocalAddress(t *testing.T) {
	for _, command := range []string{start, dns} {
		t.Run(command, func(t *testing.T) {
			p := testPanel(func() error { return nil })
			defer p.Controller.Close()
			// A stale or corrupted PAC base must never launch the browser.
			p.Address = func() string { return "localhost:0" }
			req, err := decode([]byte(command))
			if err != nil {
				t.Fatal(err)
			}
			if err := p.action(req); err != nil {
				t.Fatal(err)
			}
			end := time.Now().Add(3 * time.Second)
			for p.Controller.Snapshot().Busy != "" && time.Now().Before(end) {
				time.Sleep(time.Millisecond)
			}
			if err := p.action(app.Request{Action: "open"}); err == nil || err.Error() != "Неверный локальный адрес PAC" {
				t.Fatalf("invalid PAC was not rejected by browser launcher: %v", err)
			}
		})
	}
}
