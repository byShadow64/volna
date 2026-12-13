package strictjson

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRecord(t *testing.T) {
	const sample = `{"profile":"secure","labels":[{"name":"Волна"}]}`
	for _, input := range []string{sample, " \n" + sample + "\r\n", sample + strings.Repeat(" ", MaxBytes-len(sample))} {
		var out map[string]any
		if !Decode([]byte(input), &out) || out["profile"] != "secure" {
			t.Fatal("valid record rejected")
		}
	}
	for _, input := range []string{
		"", " ", "null", "[]", "true", sample + "{}", sample + strings.Repeat(" ", MaxBytes-len(sample)+1),
		"{\"a\":\"\xff\"}", `{"a":1,"A":2}`, `{"a":[{"key":"a","k\u0065y":"b"}]}`,
		`{"a":{"key":1,"Key":2}}`, `{"":1}`, `{"a":[}`,
	} {
		var out map[string]any
		if Decode([]byte(input), &out) {
			t.Errorf("accepted ambiguous or malformed record %q", input)
		}
	}
	var out struct{ Profile string }
	if Decode([]byte(sample), &out) {
		t.Fatal("accepted unknown field")
	}
}

func TestRejectOutOfRangeNumberInNestedRecord(t *testing.T) {
	// RawMessage permits an otherwise valid object with an unrepresentable
	// number. Walking its tokens must still reject it, including in an array.
	var dst struct{ Items json.RawMessage }
	if Decode([]byte(`{"items":[{"n":1e9999}]}`), &dst) {
		t.Fatal("accepted out-of-range numeric token")
	}
	if !Decode([]byte(`{"items":[{"n":1e99}]}`), &dst) {
		t.Fatal("rejected finite numeric token")
	}
}
