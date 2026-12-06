// Package transport provides bounded JSON Lines I/O for stdio protocols.
package transport

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

const MaxLineBytes = 1 << 20

var (
	ErrTooLong      = errors.New("line exceeds limit")
	ErrUnterminated = errors.New("unterminated line")
	ErrInvalid      = errors.New("invalid JSON object")
	ErrRead         = errors.New("line read failed")
	ErrWrite        = errors.New("line write failed")
)

// Reader reads LF-delimited JSON objects. It is not safe for concurrent use.
type Reader struct {
	input    *bufio.Reader
	terminal error
}

func NewReader(r io.Reader) *Reader {
	// Wrap the input so bufio cannot reuse a caller's potentially larger buffer.
	return &Reader{input: bufio.NewReaderSize(struct{ io.Reader }{r}, MaxLineBytes)}
}

// ReadObject returns an independent copy of the line without its LF. CRLF is
// provisionally accepted: the CR is retained as JSON whitespace and counts
// toward MaxLineBytes. A complete invalid line can be skipped, but framing and
// source errors are terminal; an oversized line is never drained.
func (r *Reader) ReadObject() ([]byte, error) {
	if r.terminal != nil {
		return nil, r.terminal
	}
	line, err := r.input.ReadSlice('\n')
	if err != nil {
		switch {
		case errors.Is(err, bufio.ErrBufferFull), len(line) >= MaxLineBytes:
			r.terminal = ErrTooLong
		case errors.Is(err, io.EOF) && len(line) == 0:
			r.terminal = io.EOF
		case errors.Is(err, io.EOF):
			r.terminal = ErrUnterminated
		default:
			r.terminal = ErrRead
		}
		return nil, r.terminal
	}
	object := line[:len(line)-1]
	if !validObject(object) {
		return nil, ErrInvalid
	}
	return bytes.Clone(object), nil
}

func validObject(data []byte) bool {
	trimmed := bytes.TrimLeft(data, " \t\r\n")
	return len(trimmed) != 0 && trimmed[0] == '{' && utf8.Valid(data) && json.Valid(data)
}
