package panel

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode"

	"github.com/byShadow64/volna/internal/app"
	"github.com/byShadow64/volna/internal/probe"
)

func TestSwitchLanguageWhileRunning(t *testing.T) {
	p := testPanel(func() error { return nil })
	var output bytes.Buffer
	input := strings.Join([]string{snapshot, `{"action":"state-en"}`, snapshot, `{"action":"state-ru"}`, quit, ""}, "\n")
	if err := p.Serve(strings.NewReader(input), &output, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	var states [4]response
	d := json.NewDecoder(&output)
	for i := range states {
		if err := d.Decode(&states[i]); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(states[i])
		if got, want := bytes.ContainsFunc(b, func(r rune) bool { return unicode.In(r, unicode.Cyrillic) }), i == 0 || i == 3; got != want || states[i].Error != "" {
			t.Fatalf("language %d: %s", i, b)
		}
		if states[i].State.Native[0].ID != "local" || states[i].State.Categories[0].ID != "ai" {
			t.Fatal("IDs changed")
		}
	}
}

func TestEnglishReportsDoNotChangeSharedMeasurements(t *testing.T) {
	report := probe.Report{Results: []probe.Result{
		{Host: "discord.com", Detail: "Ошибка DNS"},
		{Host: "chatgpt.com", Detail: "HTTP 200"},
	}}
	original := view{State: app.State{
		Reference:    &report,
		Measurements: []app.Measurement{{Profile: "local", Report: report}},
	}}
	resp := response{State: original}
	resp.localize()
	for _, state := range []view{original, resp.State} {
		want := "Ошибка DNS"
		if state.Reference != original.Reference {
			want = "DNS error"
		}
		for _, got := range []probe.Report{*state.Reference, state.Measurements[0].Report} {
			if got.Results[0].Host != "discord.com" || got.Results[0].Detail != want || got.Results[1].Detail != "HTTP 200" {
				t.Fatalf("report localization or copy failed: %+v", got)
			}
		}
	}
	if resp.State.Reference == &report {
		t.Fatal("reference report was not cloned")
	}
}

func TestEnglishQuitReportsCleanupFailure(t *testing.T) {
	p := testPanel(nil)
	var out bytes.Buffer
	cleanup := errors.New("Локальное подключение закрыто")
	err := p.Serve(strings.NewReader(`{"action":"state-en"}`+"\n"+quit), &out, func() error { return cleanup })
	var ack farewell
	d := json.NewDecoder(&out)
	if !errors.Is(err, cleanup) || d.Decode(&response{}) != nil || d.Decode(&ack) != nil || !ack.Quit || ack.Error != "The local connection is closed." {
		t.Fatalf("unexpected error %v and acknowledgement %+v", err, ack)
	}
}
