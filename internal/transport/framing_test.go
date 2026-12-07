package transport

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

// fragmentedReader models a pipe that provides no more than one byte per read.
type fragmentedReader struct{ source io.Reader }

func (r fragmentedReader) Read(p []byte) (int, error) {
	if len(p) > 1 {
		p = p[:1]
	}
	return r.source.Read(p)
}

func TestReadFragmentedSuccessiveObjects(t *testing.T) {
	r := NewReader(fragmentedReader{strings.NewReader("{}\n{\"x\":1}\n")})
	for _, want := range []string{"{}", `{"x":1}`} {
		got, err := r.ReadObject()
		if err != nil || string(got) != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	}
	if _, err := r.ReadObject(); !errors.Is(err, io.EOF) {
		t.Fatalf("final error = %v; want EOF", err)
	}
}

// dataAndErrorReader returns bytes and an error in a single Read call.
type dataAndErrorReader struct {
	data []byte
	err  error
}

func (r *dataAndErrorReader) Read(p []byte) (int, error) {
	if r.data == nil {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	if n != len(r.data) {
		panic("test buffer unexpectedly too small")
	}
	r.data = nil
	return n, r.err
}

func TestReadBytesWithError(t *testing.T) {
	for _, tc := range []struct {
		name      string
		input     string
		sourceErr error
		first     string
		firstErr  error
		secondErr error
	}{
		{"complete with EOF", "{}\n", io.EOF, "{}", nil, io.EOF},
		{"incomplete with EOF", "{}", io.EOF, "", ErrUnterminated, ErrUnterminated},
		{"complete with source error", "{}\n", errors.New("synthetic error"), "{}", nil, ErrRead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewReader(&dataAndErrorReader{data: []byte(tc.input), err: tc.sourceErr})
			got, err := r.ReadObject()
			if string(got) != tc.first || !errors.Is(err, tc.firstErr) {
				t.Fatalf("first = %q, %v; want %q, %v", got, err, tc.first, tc.firstErr)
			}
			if _, err := r.ReadObject(); !errors.Is(err, tc.secondErr) {
				t.Fatalf("second error = %v; want %v", err, tc.secondErr)
			}
		})
	}
}

func TestReadResultSurvivesBufferRefill(t *testing.T) {
	large := `{"x":"` + strings.Repeat("a", MaxLineBytes-9) + `"}`
	r := NewReader(strings.NewReader("{\"first\":1}\n" + large + "\n"))
	first, err := r.ReadObject()
	if err != nil || string(first) != `{"first":1}` {
		t.Fatalf("first = %q, %v", first, err)
	}
	second, err := r.ReadObject()
	if err != nil || string(second) != large {
		t.Fatalf("second frame invalid; length = %d, error = %v", len(second), err)
	}
	if string(first) != `{"first":1}` {
		t.Fatal("first frame changed after buffer refill")
	}
}

type wrappedEOFReader struct{ data []byte }

func (r *wrappedEOFReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, fmt.Errorf("stdin: %w", io.EOF)
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestWrappedEOF(t *testing.T) {
	r := NewReader(&wrappedEOFReader{data: []byte("{}\n")})
	if _, err := r.ReadObject(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadObject(); err != io.EOF {
		t.Fatalf("clean wrapped EOF: got %v", err)
	}
	r = NewReader(&wrappedEOFReader{data: []byte("{}")})
	if _, err := r.ReadObject(); err != ErrUnterminated {
		t.Fatalf("unterminated wrapped EOF: got %v", err)
	}
}
