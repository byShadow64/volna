package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/native"
	"github.com/byShadow64/volna/internal/probe"
)

func TestAICommands(t *testing.T) {
	for raw, want := range map[string]aiRequest{
		`{"action":"ai-auto"}`:               {action: "ai-auto"},
		`{"action":"ai-ssh"}`:                {action: "ai-ssh"},
		`{"action":"ai-local","port":1024}`:  {"ai-local", 1024},
		`{"port":65535,"action":"ai-local"}`: {"ai-local", 65535},
		" { \"action\" : \"quit\" } ":        {action: "quit"},
	} {
		if got := decodeAI([]byte(raw)); got != want {
			t.Errorf("%s decoded as %+v", raw, got)
		}
	}
	for _, port := range []string{"0", "-1", "1023", "65536", "1.5", "1e4", "null", `"1080"`, "true", "[]"} {
		raw := `{"action":"ai-local","port":` + port + "}"
		if got := decodeAI([]byte(raw)); got != (aiRequest{}) {
			t.Errorf("accepted port %s", port)
		}
	}
	for _, raw := range []string{
		"", "null", "[]", "{}", `{"action":"state"}`, `{"action":"start"}`, `{"action":"dns"}`,
		`{"Action":"ai-auto"}`, `{"action":"ai-local"}`, `{"action":"ai-ssh","port":19087}`,
		`{"action":"ai-auto","port":null}`, `{"action":"quit","port":1080}`, `{"action":"ai-auto"}{}`,
		`{"action":"ai-auto","action":"ai-ssh"}`, `{"port":1080,"port":1080,"action":"ai-local"}`,
		`{"action":"ai-local","port":1080,"host":"example.org"}`, `{"action":"ai-auto","families":{}}`,
		`{"action":"ai-ssh"}` + strings.Repeat(" ", maxAICommand), "{\"action\":\"ai-auto\"}\xff",
	} {
		if got := decodeAI([]byte(raw)); got != (aiRequest{}) {
			t.Errorf("accepted %q as %+v", raw, got)
		}
	}
}

func TestAIWindowIsolation(t *testing.T) {
	for _, args := range [][]string{nil, {"other"}, {"--ai-window", "extra"}, {"other", "--ai-window"}} {
		if err := runAI(args, nil, nil); err == nil || err.Error() != "invalid" {
			t.Fatalf("bad arguments %q: %v", args, err)
		}
	}
	input := "\xef\xbb\xbf" + `{"action":"state"}` + "\r\n" +
		strings.Repeat("x", 3*(maxAICommand+5)) + `{"action":"quit"}` + "\n" +
		`{"action":"start","profile":"local","services":["ai"]}` + "\n" +
		`{"action":"quit"}` + "\r\n" + `{"action":"state"}` + "\n"
	var out bytes.Buffer
	err := runAI([]string{"--ai-window"}, strings.NewReader(input), &out)
	want := strings.Repeat("{\"error\":\"invalid\"}\n", 3) + "{\"quit\":true}\n"
	if err != nil || out.String() != want {
		t.Fatalf("bad framing or accepted panel commands: %q, %v", out.String(), err)
	}
}

type fakeAIHub struct {
	families map[string]string
	startErr error
	closed   int
}

func (h *fakeAIHub) Address() string { return "127.0.0.1:19088" }
func (h *fakeAIHub) StartAI(f map[string]string) (*native.Session, error) {
	h.families = maps.Clone(f)
	return nil, h.startErr
}
func (h *fakeAIHub) Close() error { h.closed++; return nil }

func TestAIRecheck(t *testing.T) {
	families := map[string]string{"chatgpt.com": "tcp4", "claude.ai": "tcp6"}
	var hubs []*fakeAIHub
	w := aiWindow{
		direct: func(context.Context) (probe.Report, map[string]string) {
			return probe.Report{Total: 5, Passed: len(families)}, families
		},
		listen: func() (aiHub, error) {
			if len(hubs) > 0 && hubs[len(hubs)-1].closed != 1 {
				t.Fatal("old listener still owns the PAC port")
			}
			hub := new(fakeAIHub)
			hubs = append(hubs, hub)
			return hub, nil
		},
		ssh: func(context.Context) probe.Report { return probe.Report{Total: 5, Passed: 3} },
		local: func(_ context.Context, port uint16) probe.Report {
			if port != 1080 {
				t.Fatal(port)
			}
			return probe.Report{Total: 5, Passed: 4}
		},
	}
	check := func(action string, port uint16) aiReply {
		return w.check(t.Context(), aiRequest{action, port})
	}
	for i := range 2 {
		r := check("ai-auto", 0)
		if r.Error != "" || r.AI.Passed != 2 || !maps.Equal(r.Families, families) ||
			r.PAC != "http://127.0.0.1:19088/volna.pac" || len(hubs) != i+1 || !maps.Equal(hubs[i].families, families) {
			t.Fatal(r, hubs)
		}
		if bad := check("", 0); bad.Error != "invalid" || hubs[i].closed != 0 {
			t.Fatal("invalid command disturbed a working PAC")
		}
	}
	families = nil
	for _, test := range []struct {
		action string
		port   uint16
		passed int
	}{{"ai-local", 1080, 4}, {"ai-ssh", 0, 3}, {"ai-auto", 0, 0}} {
		r := check(test.action, test.port)
		if r.Error != "" || r.AI.Passed != test.passed || r.PAC != "" || r.Families != nil ||
			len(hubs) != 2 || hubs[1].closed != 1 || w.active != nil {
			t.Fatal(test, r)
		}
	}
}

func TestAIListenerErrors(t *testing.T) {
	for _, code := range []string{"listen", "route"} {
		hub := &fakeAIHub{startErr: errors.New("private details")}
		w := aiWindow{
			direct: func(context.Context) (probe.Report, map[string]string) {
				return probe.Report{Total: 5}, map[string]string{"gemini.google.com": "tcp6"}
			},
			listen: func() (aiHub, error) {
				if code == "listen" {
					return nil, errors.New("port in use")
				}
				return hub, nil
			},
		}
		r := w.check(t.Context(), aiRequest{action: "ai-auto"})
		if r.Error != code || r.AI == nil || r.PAC != "" || r.Families != nil || w.active != nil ||
			(code == "route" && hub.closed != 1) {
			t.Fatal(r)
		}
	}
}

func TestAIShutdown(t *testing.T) {
	for _, tc := range []struct {
		name            string
		interrupt, quit bool
	}{{"EOF", false, false}, {"quit", false, true}, {"interrupt EOF", true, false}, {"interrupt quit", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			in, send := io.Pipe()
			recv, out := io.Pipe()
			defer send.Close()
			defer recv.Close()
			timeout := time.AfterFunc(5*time.Second, func() {
				send.CloseWithError(context.DeadlineExceeded)
				recv.CloseWithError(context.DeadlineExceeded)
			})
			defer timeout.Stop()
			hub := new(fakeAIHub)
			started := make(chan struct{})
			w := aiWindow{
				direct: func(ctx context.Context) (probe.Report, map[string]string) {
					close(started)
					if tc.interrupt {
						<-ctx.Done()
					}
					return probe.Report{Total: 5}, map[string]string{"claude.ai": "tcp6"}
				},
				listen: func() (aiHub, error) { return hub, nil },
			}
			go func() {
				err := w.serve(in, out)
				out.CloseWithError(err)
				in.Close()
			}()
			if _, err := io.WriteString(send, "\xef\xbb\xbf{\"action\":\"ai-auto\"}\r\n"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("probe did not start")
			}
			dec := json.NewDecoder(recv)
			if !tc.interrupt {
				var reply aiReply
				if err := dec.Decode(&reply); err != nil || reply.AI == nil || reply.PAC == "" || hub.closed != 0 {
					t.Fatal(reply, err)
				}
			}
			if tc.quit {
				if _, err := io.WriteString(send, "{\"action\":\"quit\"}\n"); err != nil {
					t.Fatal(err)
				}
				var end json.RawMessage
				if err := dec.Decode(&end); err != nil || string(end) != `{"quit":true}` {
					t.Fatalf("quit response %q: %v", end, err)
				}
			} else {
				send.Close()
			}
			if err := dec.Decode(new(any)); err != io.EOF {
				t.Fatal("unexpected response after shutdown", err)
			}
			if (tc.interrupt && hub.families != nil) || (!tc.interrupt && hub.closed != 1) {
				t.Fatal("opened or retained a PAC after shutdown")
			}
		})
	}
}

type failingAIHub struct{ fakeAIHub }

func (h *failingAIHub) Close() error {
	h.closed++
	return io.ErrClosedPipe
}

func TestAIInterruptedPipes(t *testing.T) {
	// Reject an unfinished object even when the action itself was valid.
	if got := decodeAI([]byte(`{"action":"quit",}`)); got != (aiRequest{}) {
		t.Fatal(got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if quit, err := readAI(ctx, strings.NewReader("{\"action\":\"ai-auto\"}\n"), nil); err != nil || quit {
		t.Fatal("blocked send did not stop", err)
	}

	t.Run("reader failed", func(t *testing.T) {
		in, send := io.Pipe()
		defer in.Close()
		send.CloseWithError(io.ErrUnexpectedEOF)
		w := new(aiWindow)
		if err := w.serve(in, io.Discard); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatal("lost input failure", err)
		}
	})
	t.Run("writer failed", func(t *testing.T) {
		in := io.NopCloser(strings.NewReader("{}\n"))
		recv, out := io.Pipe()
		defer out.Close()
		recv.Close()
		h := new(fakeAIHub)
		w := aiWindow{active: h}
		if err := w.serve(in, out); !errors.Is(err, io.ErrClosedPipe) || h.closed != 1 || w.active != nil {
			t.Fatal("failed response retained listener", err)
		}
	})
	t.Run("quit cleanup failed", func(t *testing.T) {
		h := new(failingAIHub)
		w := aiWindow{active: h}
		var out bytes.Buffer
		if err := w.serve(strings.NewReader("{\"action\":\"quit\"}\n"), &out); err == nil || err.Error() != "route" || out.Len() != 0 || h.closed != 1 {
			t.Fatal("acknowledged quit despite cleanup error", err, out.String())
		}
	})
	t.Run("recheck cleanup failed", func(t *testing.T) {
		h := new(failingAIHub)
		w := aiWindow{active: h}
		if reply := w.check(t.Context(), aiRequest{action: "ai-auto"}); reply.Error != "route" || h.closed != 1 || reply.PAC != "" {
			t.Fatal("kept a stale AI route", reply)
		}
	})
}
