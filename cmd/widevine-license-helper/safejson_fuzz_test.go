package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// Protocol and configuration member names from the wire contract. Keep this
// independent of the production list so the oracle catches missing names.
var fuzzRecognizedFrameNames = []string{"version", "message", "data", "api", "asin", "pssh_b64", "license_b64", "api_key", "scheme", "service", "service_certificate_b64", "get_cached_keys"}

// FuzzSafeJSON checks that every input safeJSON accepts is valid UTF-8 JSON
// with no duplicate member names, no case variants of recognized names, no
// unpaired surrogate escapes, and nesting within the documented bound
// (containers at depths 0 through 64). The checks use a decoder walk
// independent of safeJSON.
func FuzzSafeJSON(f *testing.F) {
	for _, s := range []string{
		`{"version":1,"message":"check","data":{"api":"widevine"}}`,
		`{"version":1,"message":"widevine_start","data":{"asin":"B0","pssh_b64":"AAAA"}}`,
		`{"api_key":"k","scheme":"L3","service_certificate_b64":"AA==","get_cached_keys":true}`,
		`{"Version":1}`, `{"a":1,"a":2}`, `{"x":"\ud83d\ude00"}`, `{"x":"\udc00"}`, `{"x":"\ud800\u0041"}`,
		`{"\udc00":1}`, `{"x":"\uFFFD\ud800\udc00"}`, `[[[]]]`, `{"x":"\\u0041"}`, "{\"x\":\"\xff\"}", `{"data":{"API":"widevine"}}`,
	} {
		f.Add([]byte(s))
	}
	for _, name := range fuzzRecognizedFrameNames {
		f.Add([]byte(`{"` + strings.ToUpper(name) + `":1}`))
		f.Add([]byte(`{"nested":{"` + strings.ToUpper(name[:1]) + name[1:] + `":1}}`))
	}
	f.Add([]byte("2" + strings.Repeat("0", 400))) // beyond float64; safeJSON uses UseNumber
	f.Fuzz(func(t *testing.T, data []byte) {
		if !safeJSON(data) {
			return
		}
		if !utf8.Valid(data) || !json.Valid(data) {
			t.Fatalf("accepted invalid JSON %q", data)
		}
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber() // as safeJSON does; numbers may exceed float64
		maxDepth := -1
		replaced := 0 // U+FFFD in decoded names and strings
		var walk func(depth int)
		walk = func(depth int) {
			tok, err := d.Token()
			if err != nil {
				t.Fatalf("accepted JSON did not decode: %v", err)
			}
			delim, ok := tok.(json.Delim)
			if !ok {
				if s, ok := tok.(string); ok {
					replaced += strings.Count(s, string(utf8.RuneError))
				}
				return
			}
			if depth > maxDepth {
				maxDepth = depth
			}
			seen := map[string]bool{}
			for d.More() {
				if delim == '{' {
					k, err := d.Token()
					if err != nil {
						t.Fatalf("accepted JSON did not decode: %v", err)
					}
					name := k.(string)
					replaced += strings.Count(name, string(utf8.RuneError))
					if seen[name] {
						t.Fatalf("accepted duplicate member %q", name)
					}
					seen[name] = true
					for _, c := range fuzzRecognizedFrameNames {
						if name != c && strings.EqualFold(name, c) {
							t.Fatalf("accepted case variant %q of %q", name, c)
						}
					}
				}
				walk(depth + 1)
			}
			if _, err := d.Token(); err != nil {
				t.Fatalf("accepted JSON did not decode: %v", err)
			}
		}
		walk(0)
		if maxDepth > 64 {
			t.Fatalf("accepted container at depth %d", maxDepth)
		}
		if written := explicitReplacementChars(data); replaced != written {
			t.Fatalf("accepted input that decodes to %d U+FFFD but contains %d (unpaired surrogate escape): %q", replaced, written, data)
		}
	})
}

// explicitReplacementChars counts U+FFFD written literally in valid JSON data,
// as raw UTF-8 or as a \ufffd escape. encoding/json decodes an unpaired
// surrogate escape to U+FFFD, so decoded strings holding more U+FFFD than this
// mean the input had one. Escapes are found by skipping each backslash's
// escaped character, with no surrogate logic shared with the code under test.
func explicitReplacementChars(data []byte) int {
	n := bytes.Count(data, []byte(string(utf8.RuneError)))
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' || i+1 >= len(data) {
			continue
		}
		if data[i+1] == 'u' && i+6 <= len(data) && strings.EqualFold(string(data[i+2:i+6]), "fffd") {
			n++
		}
		i++ // the escaped character is never the start of another escape
	}
	return n
}
