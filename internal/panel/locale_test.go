package panel

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode"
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
