package transport

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

type recordingWriter struct {
	bytes.Buffer
	writes    int
	flushes   int
	chunkSize int
	writeErr  error
	flushErr  error
	zero      bool
	badCount  bool
}

func (w *recordingWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.zero {
		return 0, nil
	}
	if w.badCount {
		return len(p) + 1, nil
	}
	if w.chunkSize > 0 && len(p) > w.chunkSize {
		p = p[:w.chunkSize]
	}
	n, _ := w.Buffer.Write(p)
	return n, w.writeErr
}

func (w *recordingWriter) Flush() error {
	w.flushes++
	if w.Len() == 0 || w.Bytes()[w.Len()-1] != '\n' {
		return errors.New("flush before complete frame")
	}
	return w.flushErr
}

func TestWriteObject(t *testing.T) {
	exact := strings.Repeat("a", MaxLineBytes-9)
	for _, tc := range []struct {
		name  string
		value any
		want  string
		err   error
	}{
		{"object", map[string]int{"x": 1}, `{"x":1}` + "\n", nil},
		{"exact limit", map[string]string{"x": exact}, `{"x":"` + exact + `"}` + "\n", nil},
		{"one byte over", map[string]string{"x": exact + "a"}, "", ErrTooLong},
		{"multibyte", map[string]string{"x": "é"}, `{"x":"é"}` + "\n", nil},
		{"escaped newline", map[string]string{"x": "a\nb"}, `{"x":"a\nb"}` + "\n", nil},
		{"multiline raw object", json.RawMessage("{\n\"x\":1\n}"), `{"x":1}` + "\n", nil},
		{"array", []int{1}, "", ErrInvalid},
		{"null", nil, "", ErrInvalid},
		{"scalar", 42, "", ErrInvalid},
		{"malformed raw", json.RawMessage(`{"x":`), "", ErrInvalid},
		{"multiple objects", json.RawMessage(`{}{}`), "", ErrInvalid},
		{"invalid UTF8 raw", json.RawMessage("{\"x\":\"\xff\"}"), "", ErrInvalid},
		{"marshal error", map[string]any{"x": make(chan int)}, "", ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := &recordingWriter{}
			w := NewWriter(out)
			if err := w.WriteObject(tc.value); err != tc.err {
				t.Fatalf("error = %v; want %v", err, tc.err)
			}
			if out.String() != tc.want {
				t.Fatalf("unexpected output (length %d; want %d)", out.Len(), len(tc.want))
			}
			if tc.err != nil {
				if out.writes != 0 || out.flushes != 0 {
					t.Fatal("invalid object touched output")
				}
				if err := w.WriteObject(map[string]int{}); err != nil || out.String() != "{}\n" {
					t.Fatalf("valid object after validation failure: %v", err)
				}
			} else if out.flushes != 1 || out.Len() > MaxLineBytes {
				t.Fatalf("flushes = %d; bytes = %d", out.flushes, out.Len())
			}
		})
	}
}

func TestWriteSuccessiveObjectsAndPartialWrites(t *testing.T) {
	out := &recordingWriter{chunkSize: 2}
	w := NewWriter(out)
	for _, x := range []int{1, 2} {
		if err := w.WriteObject(map[string]int{"x": x}); err != nil {
			t.Fatal(err)
		}
	}
	if out.String() != "{\"x\":1}\n{\"x\":2}\n" || out.writes <= 2 || out.flushes != 2 {
		t.Fatalf("output = %q; writes = %d; flushes = %d", out.String(), out.writes, out.flushes)
	}
	r := NewReader(bytes.NewReader(out.Bytes()))
	for _, want := range []string{`{"x":1}`, `{"x":2}`} {
		if got, err := r.ReadObject(); err != nil || string(got) != want {
			t.Fatalf("round trip = %q, %v; want %q", got, err, want)
		}
	}
}

func TestWriteFlushesBufferedOutput(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(bufio.NewWriter(&out))
	if err := w.WriteObject(map[string]int{}); err != nil || out.String() != "{}\n" {
		t.Fatalf("buffered output = %q, %v", out.String(), err)
	}
}

func TestWriteBoundedErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		out     *recordingWriter
		flushes int
	}{
		{"no progress", &recordingWriter{zero: true}, 0},
		{"invalid count", &recordingWriter{badCount: true}, 0},
		{"partial with error", &recordingWriter{chunkSize: 1, writeErr: errors.New("synthetic write error")}, 0},
		{"flush error", &recordingWriter{flushErr: errors.New("synthetic flush error")}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := NewWriter(tc.out)
			if err := w.WriteObject(map[string]int{}); err != ErrWrite {
				t.Fatalf("error = %v; want bounded ErrWrite", err)
			}
			writes := tc.out.writes
			if tc.out.flushes != tc.flushes {
				t.Fatalf("flushes = %d; want %d", tc.out.flushes, tc.flushes)
			}
			if err := w.WriteObject(map[string]int{}); err != ErrWrite || tc.out.writes != writes || tc.out.flushes != tc.flushes {
				t.Fatal("writer used output after terminal error")
			}
		})
	}
}

func TestValidateMatchesWriteObjectWithoutWriting(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	for _, tc := range []struct {
		value any
		want  error
	}{
		{map[string]string{"a": "b"}, nil},
		{map[string]string{"a": strings.Repeat("x", MaxLineBytes)}, ErrTooLong},
		{[]int{1}, ErrInvalid},
		{func() {}, ErrInvalid},
	} {
		if err := w.Validate(tc.value); err != tc.want {
			t.Fatalf("Validate(%T) = %v, want %v", tc.value, err, tc.want)
		}
		if out.Len() != 0 {
			t.Fatal("Validate wrote output")
		}
		if err := NewWriter(io.Discard).WriteObject(tc.value); err != tc.want {
			t.Fatalf("WriteObject(%T) = %v, want %v", tc.value, err, tc.want)
		}
	}
}
