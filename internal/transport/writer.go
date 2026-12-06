package transport

import (
	"bytes"
	"encoding/json"
	"io"
)

// Writer writes LF-delimited JSON objects. It is not safe for concurrent use.
type Writer struct {
	output io.Writer
	failed bool
}

func NewWriter(w io.Writer) *Writer { return &Writer{output: w} }

// WriteObject serializes and validates a whole JSON object before touching the
// output. The encoded frame, including LF, must fit MaxLineBytes; the limit
// bounds the frame, not temporary allocations made by json.Marshal. Ordinary
// Go strings follow encoding/json's UTF-8 replacement semantics; the actual
// encoded bytes must be valid UTF-8. A destination with Flush() error is
// flushed once per complete frame. Output errors are terminal, because the
// stream may contain a partial frame; validation errors are not terminal.
func (w *Writer) WriteObject(value any) error {
	if w.failed {
		return ErrWrite
	}
	data, err := json.Marshal(value)
	if err != nil {
		return ErrInvalid
	}
	if len(data) >= MaxLineBytes {
		return ErrTooLong
	}
	if !validObject(data) || bytes.IndexByte(data, '\n') >= 0 {
		return ErrInvalid
	}
	frame := append(data, '\n')
	for len(frame) > 0 {
		n, err := w.output.Write(frame)
		if err != nil || n <= 0 || n > len(frame) {
			w.failed = true
			return ErrWrite
		}
		frame = frame[n:]
	}
	if flusher, ok := w.output.(interface{ Flush() error }); ok {
		if err := flusher.Flush(); err != nil {
			w.failed = true
			return ErrWrite
		}
	}
	return nil
}
