package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

type countedReader struct {
	input string
	reads int
}

func (r *countedReader) Read(p []byte) (int, error) {
	r.reads++
	if r.input == "" {
		return 0, io.EOF
	}
	n := copy(p, r.input)
	r.input = r.input[n:]
	return n, nil
}
func TestUnsupportedPlatformCheck(t *testing.T) {
	t.Setenv("WIDEVINE_HELPER_CONFIG", "/synthetic/nonexistent")
	in := &countedReader{input: `{"version":1,"message":"check","data":{"api":"widevine"}}` + "\n"}
	var out bytes.Buffer
	status := runSession(in, &out, options{supported: false})
	if status == 0 || out.String() != `{"version":1,"message":"error","error_code":"helper_configuration_error"}`+"\n" {
		t.Fatalf("unsupported check status=%d reply=%q", status, out.String())
	}
	if in.reads != 1 {
		t.Fatalf("unexpected extra input reads: %d", in.reads)
	}
}
func TestSupportedPlatformSetupEOF(t *testing.T) {
	t.Setenv("WIDEVINE_HELPER_CONFIG", "/synthetic/nonexistent")
	var out bytes.Buffer
	if status := runSession(strings.NewReader(`{"version":1,"message":"check","data":{"api":"widevine"}}`+"\n"), &out, options{supported: true}); status != 0 || !strings.Contains(out.String(), `"message":"check_ok"`) {
		t.Fatalf("supported setup: %d %q", status, out.String())
	}
}
