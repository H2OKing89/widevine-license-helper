package transport

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestReadObject(t *testing.T) {
	exact := `{"x":"` + strings.Repeat("a", MaxLineBytes-9) + `"}` + "\n"
	if len(exact) != MaxLineBytes {
		t.Fatalf("bad fixture size: %d", len(exact))
	}
	for _, tc := range []struct {
		name  string
		input string
		want  error
	}{
		{"exact limit", exact, nil},
		{"one byte over", " " + exact, ErrTooLong},
		{"oversize without LF", strings.Repeat("x", MaxLineBytes+1), ErrTooLong},
		{"full limit without LF", strings.Repeat("x", MaxLineBytes), ErrTooLong},
		{"empty EOF", "", io.EOF},
		{"unterminated", `{}`, ErrUnterminated},
		{"blank", "\n", ErrInvalid},
		{"bad UTF8", "{\"x\":\"\xff\"}\n", ErrInvalid},
		{"two objects", "{}{}\n", ErrInvalid},
		{"array", "[]\n", ErrInvalid},
		{"null", "null\n", ErrInvalid},
		{"scalar", "42\n", ErrInvalid},
		{"string", `"text"` + "\n", ErrInvalid},
		{"broken JSON", "{\n", ErrInvalid},
		{"CRLF (provisional)", "{}\r\n", nil},
		{"CRLF counts toward limit", exact[:len(exact)-1] + "\r\n", ErrTooLong},
		{"JSON whitespace", " \t{} \t\n", nil},
		{"multibyte", `{"x":"é"}` + "\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewReader(strings.NewReader(tc.input)).ReadObject()
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v; want %v", err, tc.want)
			}
			if tc.want == nil && !bytes.Equal(got, []byte(tc.input[:len(tc.input)-1])) {
				t.Fatal("object bytes changed")
			}
			if tc.want != nil && got != nil {
				t.Fatal("returned bytes on failure")
			}
		})
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("synthetic source error") }

func TestReadBoundedErrors(t *testing.T) {
	r := NewReader(io.MultiReader(strings.NewReader("{"), errorReader{}))
	if got, err := r.ReadObject(); got != nil || err != ErrRead {
		t.Fatalf("read error = %v; want bounded ErrRead", err)
	}
	if _, err := r.ReadObject(); err != ErrRead {
		t.Fatalf("read after source failure = %v", err)
	}

	source := strings.NewReader(strings.Repeat("x", 2*MaxLineBytes) + "\n{}\n")
	r = NewReader(source)
	if _, err := r.ReadObject(); err != ErrTooLong {
		t.Fatalf("oversize error = %v", err)
	}
	remaining := source.Len()
	if remaining < MaxLineBytes {
		t.Fatal("read ahead past the line limit")
	}
	if _, err := r.ReadObject(); err != ErrTooLong || source.Len() != remaining {
		t.Fatal("oversize frame should be terminal without draining")
	}
}

func TestReadRecoversAfterCompleteInvalidLine(t *testing.T) {
	r := NewReader(strings.NewReader("[]\n{}\n"))
	if _, err := r.ReadObject(); err != ErrInvalid {
		t.Fatalf("invalid line = %v", err)
	}
	if got, err := r.ReadObject(); err != nil || string(got) != "{}" {
		t.Fatalf("next complete line = %q, %v", got, err)
	}
}

func TestReadSuccessiveObjects(t *testing.T) {
	r := NewReader(strings.NewReader("{}\n{\"x\":1}\n"))
	first, err := r.ReadObject()
	if err != nil || string(first) != "{}" {
		t.Fatalf("first = %q, %v", first, err)
	}
	second, err := r.ReadObject()
	if err != nil || string(second) != `{"x":1}` {
		t.Fatalf("second = %q, %v", second, err)
	}
	if string(first) != "{}" {
		t.Fatal("first result overwritten")
	}
	if _, err := r.ReadObject(); !errors.Is(err, io.EOF) {
		t.Fatalf("end = %v", err)
	}
}
