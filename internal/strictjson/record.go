// Package strictjson validates the small local records used by the desktop
// protocol and saved selections. The two formats have the same size limit.
package strictjson

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"
)

const MaxBytes = 16 << 10

// Decode accepts one object. Callers discard dst on any failure.
func Decode(data []byte, dst any) bool {
	return DecodeLimit(data, dst, MaxBytes)
}

// DecodeLimit applies the same checks to larger, explicitly bounded local files.
func DecodeLimit(data []byte, dst any, limit int) bool {
	if len(data) > limit || !utf8.Valid(data) {
		return false
	}
	data = bytes.Trim(data, " \t\n\r")
	if len(data) == 0 || data[0] != '{' {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && dec.Decode(new(any)) == io.EOF &&
		uniqueKeys(json.NewDecoder(bytes.NewReader(data)))
}

func asciiKey(name string) bool {
	for i := range len(name) {
		if name[i] >= utf8.RuneSelf {
			return false
		}
	}
	return name != ""
}

// A struct decoder silently overwrites duplicate fields and merges repeated
// maps. Check the already validated record before dispatching any command,
// including quit. Known field names and all route IDs are ASCII.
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
			if err != nil || !ok || !asciiKey(name) {
				return false
			}
			name = strings.ToUpper(name)
			if seen[name] || !uniqueKeys(dec) {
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
