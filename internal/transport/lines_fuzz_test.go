package transport

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"unicode/utf8"
)

// FuzzReadObject checks framing against a simple split on LF: every complete
// line yields either that exact line (if it is a valid JSON object) or
// ErrInvalid, and the stream ends with io.EOF or ErrUnterminated.
func FuzzReadObject(f *testing.F) {
	for _, s := range []string{
		"", "{}\n", "{\"a\":1}\r\n", "[]\n", " {\"x\":\"\\u00e9\"}\n{}\n", "{}",
		"\xff\n", "{\"a\":1}\n\n{}\n", "{\"a\":\"\\ud800\"}\n", "null\n{\"b\":[1,2]}",
	} {
		f.Add([]byte(s))
	}
	// Final fragments on either side of the buffer limit.
	f.Add(bytes.Repeat([]byte{'a'}, MaxLineBytes-1))
	f.Add(bytes.Repeat([]byte{'a'}, MaxLineBytes))
	f.Fuzz(func(t *testing.T, data []byte) {
		lines := bytes.Split(data, []byte{'\n'})
		complete := lines[:len(lines)-1]
		r := NewReader(bytes.NewReader(data))
		for i, line := range complete {
			if len(line)+1 > MaxLineBytes {
				return // oversized framing is covered by the unit tests
			}
			obj, err := r.ReadObject()
			trimmed := bytes.TrimLeft(line, " \t\r\n")
			want := len(trimmed) > 0 && trimmed[0] == '{' && utf8.Valid(line) && json.Valid(line)
			switch {
			case err == nil && want:
				if !bytes.Equal(obj, line) {
					t.Fatalf("line %d: got %q, want %q", i, obj, line)
				}
			case errors.Is(err, ErrInvalid) && !want:
			default:
				t.Fatalf("line %d %q: err=%v, want valid=%v", i, line, err, want)
			}
		}
		_, err := r.ReadObject()
		var wantEnd error
		switch last := len(lines[len(lines)-1]); {
		case last == 0:
			wantEnd = io.EOF
		case last >= MaxLineBytes:
			wantEnd = ErrTooLong // the reader's buffer fills before LF or EOF
		default:
			wantEnd = ErrUnterminated
		}
		if !errors.Is(err, wantEnd) {
			t.Fatalf("end: got %v, want %v", err, wantEnd)
		}
		if _, again := r.ReadObject(); !errors.Is(again, wantEnd) {
			t.Fatalf("terminal error not sticky: %v", again)
		}
	})
}
