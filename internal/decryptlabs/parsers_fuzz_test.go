package decryptlabs

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

var fuzzWidevineSystemID = []byte{0xed, 0xef, 0x8b, 0xa9, 0x79, 0xd6, 0x4a, 0xce, 0xa3, 0xc8, 0x27, 0xdc, 0xd5, 0x1d, 0x21, 0xed}

// referencePSSH is an independent, sequential reading of a complete PSSH box:
// size (or 64-bit largesize), "pssh", version 0 or 1 with zero flags, the
// Widevine system ID, a version 1 KID list, then data that ends the box.
func referencePSSH(b []byte) bool {
	r := b
	take := func(n uint64) ([]byte, bool) {
		if uint64(len(r)) < n {
			return nil, false
		}
		v := r[:n]
		r = r[n:]
		return v, true
	}
	h, ok := take(8)
	if !ok || string(h[4:]) != "pssh" {
		return false
	}
	size := uint64(binary.BigEndian.Uint32(h))
	switch size {
	case 0:
		return false
	case 1:
		l, ok := take(8)
		if !ok {
			return false
		}
		size = binary.BigEndian.Uint64(l)
	}
	if size != uint64(len(b)) {
		return false
	}
	vf, ok := take(4)
	if !ok || vf[0] > 1 || vf[1]|vf[2]|vf[3] != 0 {
		return false
	}
	if sys, ok := take(16); !ok || !bytes.Equal(sys, fuzzWidevineSystemID) {
		return false
	}
	if vf[0] == 1 {
		c, ok := take(4)
		if !ok {
			return false
		}
		if _, ok := take(uint64(binary.BigEndian.Uint32(c)) * 16); !ok {
			return false
		}
	}
	d, ok := take(4)
	if !ok {
		return false
	}
	_, ok = take(uint64(binary.BigEndian.Uint32(d)))
	return ok && len(r) == 0
}

func fuzzBox(version byte, kids int, data []byte, large bool) []byte {
	var body []byte
	body = append(body, version, 0, 0, 0)
	body = append(body, fuzzWidevineSystemID...)
	if version == 1 {
		body = binary.BigEndian.AppendUint32(body, uint32(kids))
		body = append(body, bytes.Repeat([]byte{0x5a}, 16*kids)...)
	}
	body = binary.BigEndian.AppendUint32(body, uint32(len(data)))
	body = append(body, data...)
	if large {
		box := binary.BigEndian.AppendUint32(nil, 1)
		box = append(box, "pssh"...)
		box = binary.BigEndian.AppendUint64(box, uint64(16+len(body)))
		return append(box, body...)
	}
	box := binary.BigEndian.AppendUint32(nil, uint32(8+len(body)))
	box = append(box, "pssh"...)
	return append(box, body...)
}

func FuzzValidPSSH(f *testing.F) {
	seed, _ := base64.StdEncoding.DecodeString(pssh)
	f.Add(seed)
	f.Add(fuzzBox(0, 0, []byte{0x08, 0x01}, false))
	f.Add(fuzzBox(1, 2, []byte{0x12, 0x10}, false))
	f.Add(fuzzBox(1, 0, nil, true))
	f.Add(fuzzBox(0, 0, nil, true))
	f.Add([]byte("AAAAIHBzc2gAAAAA7e+LqXnWSs6jyCfc1R0h7QAAAAA="))
	// Valid boxes whose encoding is exactly at, and just past, the 1 MiB limit.
	limitBox := maxBase64ValueBytes / 4 * 3
	f.Add(fuzzBox(0, 0, make([]byte, limitBox-32), false))
	f.Add(fuzzBox(0, 0, make([]byte, limitBox-32+1), false))
	f.Fuzz(func(t *testing.T, data []byte) {
		// Raw bytes as a canonical base64 box must match the reference, within
		// the 1 MiB limit on encoded values; anything longer is rejected.
		encoded := base64.StdEncoding.EncodeToString(data)
		want := referencePSSH(data) && len(encoded) <= maxBase64ValueBytes
		if got := validPSSH(encoded); got != want {
			t.Fatalf("validPSSH=%v reference=%v for %x", got, want, data)
		}
		// Raw bytes as the protocol string: accepted only if canonical and valid.
		if validPSSH(string(data)) {
			b, err := base64.StdEncoding.Strict().DecodeString(string(data))
			if err != nil || base64.StdEncoding.EncodeToString(b) != string(data) || !referencePSSH(b) {
				t.Fatalf("accepted non-canonical or invalid box %q", data)
			}
		}
	})
}

// jsonObjects reports the member names of every object in b, in order, the
// nesting depth, and how many U+FFFD the decoded names and strings hold, using
// a decoder walk independent of the code under test. b must be valid JSON.
func jsonObjects(t *testing.T, b []byte) (objects [][]string, depth, replaced int) {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var walk func(level int)
	walk = func(level int) {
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
		if level+1 > depth {
			depth = level + 1
		}
		var names []string
		for d.More() {
			if delim == '{' {
				k, err := d.Token()
				if err != nil {
					t.Fatalf("accepted JSON did not decode: %v", err)
				}
				names = append(names, k.(string))
				replaced += strings.Count(k.(string), string(utf8.RuneError))
			}
			walk(level + 1)
		}
		if _, err := d.Token(); err != nil {
			t.Fatalf("accepted JSON did not decode: %v", err)
		}
		if delim == '{' {
			objects = append(objects, names)
		}
	}
	walk(0)
	return objects, depth, replaced
}

func checkMemberNames(t *testing.T, objects [][]string, recognized []string) {
	t.Helper()
	for _, names := range objects {
		seen := map[string]bool{}
		for _, n := range names {
			if seen[n] {
				t.Fatalf("accepted duplicate member %q", n)
			}
			seen[n] = true
			for _, c := range recognized {
				if n != c && strings.EqualFold(n, c) {
					t.Fatalf("accepted case variant %q of %q", n, c)
				}
			}
		}
	}
}

// Provider response member names from the adapter contract. Keep this list
// independent of production so the oracle catches missing names.
var fuzzRecognizedProviderNames = []string{"message", "message_type", "challenge", "session_id", "scheme", "cached_keys", "keys", "kid", "key", "type"}

func FuzzValidateJSON(f *testing.F) {
	for _, s := range []string{
		`{}`, `[]`, `{"message":"success","keys":[]}`, `{"Message":1}`, `{"a":1,"a":2}`,
		`{"x":"\ud83d\ude00"}`, `{"x":"\ud800"}`, `{"\udc00":1}`, `{"x":"\ufffd\ud800"}`, `[[[[]]]]`, `{"cached_keys":"--key a:b"}`, "\"\xff\"",
	} {
		f.Add([]byte(s))
	}
	for _, name := range fuzzRecognizedProviderNames {
		f.Add([]byte(`{"` + strings.ToUpper(name) + `":1}`))
		f.Add([]byte(`{"nested":{"` + strings.ToUpper(name[:1]) + name[1:] + `":1}}`))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if validateJSON(data) != nil {
			return
		}
		if !utf8.Valid(data) || !json.Valid(data) {
			t.Fatalf("accepted invalid JSON %q", data)
		}
		objects, depth, replaced := jsonObjects(t, data)
		if depth > maxJSONDepth {
			t.Fatalf("accepted nesting depth %d", depth)
		}
		if written := explicitReplacementChars(data); replaced != written {
			t.Fatalf("accepted input that decodes to %d U+FFFD but contains %d (unpaired surrogate escape): %q", replaced, written, data)
		}
		checkMemberNames(t, objects, fuzzRecognizedProviderNames)
	})
}

func FuzzParseKeys(f *testing.F) {
	kid, key := strings.Repeat("ab", 16), strings.Repeat("cd", 16)
	for _, s := range []string{
		`[{"kid":"` + kid + `","key":"` + key + `"}]`,
		`[{"kid":"` + kid + `","key":"` + key + `","type":"CONTENT"}]`,
		`[{"kid":"` + kid + `","key":"` + key + `"},{"kid":"` + kid + `","key":"` + key + `"}]`,
		`"` + kid + `:` + key + `"`,
		`"--key ` + kid + `:` + key + `\n--key ` + key + `:` + kid + `"`,
		`[]`, `""`, `[{"kid":"","key":""}]`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		keys, err := parseKeys(json.RawMessage(data))
		if err != nil {
			if !errors.Is(err, ErrResponse) || keys != nil {
				t.Fatalf("unexpected failure result %v, %v", keys, err)
			}
			return
		}
		if len(keys) == 0 {
			t.Fatal("accepted an empty key list")
		}
		seen := map[string]bool{}
		for _, k := range keys {
			for _, v := range []string{k.KIDB64, k.KeyB64} {
				b, err := base64.StdEncoding.Strict().DecodeString(v)
				if err != nil || len(b) != 16 || base64.StdEncoding.EncodeToString(b) != v {
					t.Fatalf("returned a value that is not 16 canonical base64 bytes: %q", v)
				}
			}
			if seen[k.KIDB64] {
				t.Fatalf("returned duplicate KID %q", k.KIDB64)
			}
			seen[k.KIDB64] = true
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
