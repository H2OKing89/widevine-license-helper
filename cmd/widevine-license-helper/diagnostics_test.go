package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// countingWriter records each write and can fail, short-write or block.
type countingWriter struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	writes  int
	failAt  int // 1-based write number that fails; 0 never
	short   bool
	block   chan struct{}
	blocked chan struct{}
}

func (w *countingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.writes++
	n := w.writes
	w.mu.Unlock()
	if w.block != nil {
		if w.blocked != nil {
			close(w.blocked)
		}
		<-w.block
		return 0, errors.New("synthetic unblocked")
	}
	if w.failAt != 0 && n >= w.failAt {
		if w.short {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.buf.Write(p[:len(p)/2])
			return len(p) / 2, nil
		}
		return 0, errors.New("synthetic write failure")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}
func (w *countingWriter) String() string { w.mu.Lock(); defer w.mu.Unlock(); return w.buf.String() }
func (w *countingWriter) Writes() int    { w.mu.Lock(); defer w.mu.Unlock(); return w.writes }

// decodeDiagLines strictly decodes diagnostic lines and checks the schema:
// known fields only, allowlisted values, contiguous sequence numbers and
// bounded numbers and sizes.
func decodeDiagLines(t *testing.T, raw string) []diagRecord {
	t.Helper()
	if len(raw) > maxDiagFileBytes {
		t.Fatalf("diagnostic file has %d bytes", len(raw))
	}
	if raw == "" {
		return nil
	}
	if !strings.HasSuffix(raw, "\n") {
		t.Fatalf("diagnostic file ends with a partial record")
	}
	var out []diagRecord
	for i, line := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
		if len(line)+1 > maxDiagRecordBytes {
			t.Fatalf("record %d has %d bytes", i+1, len(line)+1)
		}
		d := json.NewDecoder(strings.NewReader(line))
		d.DisallowUnknownFields()
		var r diagRecord
		if err := d.Decode(&r); err != nil {
			t.Fatalf("record %d is not schema-valid: %v", i+1, err)
		}
		var extra json.RawMessage
		if err := d.Decode(&extra); err != io.EOF {
			t.Fatalf("record %d has trailing data", i+1)
		}
		if r.V != diagSchemaVersion || r.Seq != i+1 || r.TMS < 0 || r.TMS > maxDiagMillis || !r.valid() {
			t.Fatalf("record %d violates the schema: %+v", i+1, r)
		}
		out = append(out, r)
	}
	return out
}

// summarize renders the categorical part of each record for comparison.
func summarize(records []diagRecord) string {
	var parts []string
	for _, r := range records {
		s := r.Event
		for _, kv := range [][2]string{{"step", r.Step}, {"branch", r.Branch}, {"outcome", r.Outcome}, {"error", r.Error}, {"stage", r.Stage}} {
			if kv[1] != "" {
				s += " " + kv[0] + "=" + kv[1]
			}
		}
		if r.HTTPStatus != 0 {
			s += " http_status=" + itoa(r.HTTPStatus)
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "\n")
}
func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestDiagnosticSinkWritesVersionedAllowlistedRecords(t *testing.T) {
	w := &countingWriter{}
	d := newDiagSink(w, nil)
	d.event(diagSessionOpen)
	d.providerCall(diagStepGetRequest, nil, 0, 1500*time.Millisecond, diagBranchCachedKeys)
	d.providerCall(diagStepDecryptResponse, errors.New("x"), 403, -time.Second, "")
	d.end(diagOutcomeOK, "", "", diagBranchCachedKeys, 90*time.Minute)
	records := decodeDiagLines(t, w.String())
	want := "session_open\nprovider_call step=get_request branch=cached_keys outcome=ok\nprovider_call step=decrypt_response outcome=error error=invalid_provider_response http_status=403\nsession_end branch=cached_keys outcome=ok"
	if got := summarize(records); got != want {
		t.Fatalf("records:\n%s\nwant:\n%s", got, want)
	}
	if *records[1].DurationMS != 1500 || *records[2].DurationMS != 0 || *records[3].DurationMS != maxDiagMillis {
		t.Fatalf("durations not bounded: %d %d %d", *records[1].DurationMS, *records[2].DurationMS, *records[3].DurationMS)
	}
	if d.failed() {
		t.Fatal("healthy sink reported failure")
	}
}

func TestDiagnosticSinkOmitsOutOfRangeHTTPStatus(t *testing.T) {
	for _, status := range []int{-1, 99, 600, 1 << 30} {
		w := &countingWriter{}
		d := newDiagSink(w, nil)
		d.providerCall(diagStepGetRequest, errors.New("x"), status, 0, "")
		records := decodeDiagLines(t, w.String())
		want := "provider_call step=get_request outcome=error error=invalid_provider_response"
		if len(records) != 1 || summarize(records) != want || records[0].HTTPStatus != 0 || strings.Contains(w.String(), "http_status") {
			t.Fatalf("status %d: %q", status, w.String())
		}
	}
}

func TestDiagnosticSinkRejectsUnlistedValues(t *testing.T) {
	for _, r := range []diagRecord{
		{Event: "free_text"},
		{Event: diagProviderCall, Step: "https://example.invalid/?sig=1"},
		{Event: diagProviderCall, Branch: "maybe"},
		{Event: diagSessionEnd, Outcome: "fine"},
		{Event: diagSessionEnd, Error: "synthetic provider error text"},
		{Event: diagSessionEnd, Stage: "anywhere"},
		{Event: diagProviderCall, HTTPStatus: 1000},
	} {
		w := &countingWriter{}
		d := newDiagSink(w, nil)
		d.emit(r)
		d.event(diagSessionOpen)
		if w.Writes() != 0 || !d.failed() {
			t.Fatalf("unlisted record %+v was written or did not disable the sink", r)
		}
	}
}

func TestDiagnosticSinkBoundsRecordsAndBytes(t *testing.T) {
	w := &countingWriter{}
	d := newDiagSink(w, nil)
	for i := 0; i < maxDiagRecords+5; i++ {
		d.event(diagStartReceived)
	}
	if w.Writes() != maxDiagRecords || !d.failed() || len(w.String()) > maxDiagFileBytes {
		t.Fatalf("writes %d bytes %d failed %v", w.Writes(), len(w.String()), d.failed())
	}
	decodeDiagLines(t, w.String())
}

func TestDiagnosticSinkStopsAfterWriteFailure(t *testing.T) {
	for _, short := range []bool{false, true} {
		w := &countingWriter{failAt: 2, short: short}
		d := newDiagSink(w, nil)
		d.event(diagSessionOpen)
		d.event(diagCheckOKSent)
		d.event(diagStartReceived)
		d.end(diagOutcomeOK, "", "", "", 0)
		if w.Writes() != 2 || !d.failed() {
			t.Fatalf("short=%v: writes %d failed %v", short, w.Writes(), d.failed())
		}
		if strings.Contains(w.String(), diagSessionEnd) {
			t.Fatal("session_end written after a failure")
		}
	}
}

func TestDiagnosticSinkWriteTimeout(t *testing.T) {
	w := &countingWriter{block: make(chan struct{}), blocked: make(chan struct{})}
	defer close(w.block)
	d := newDiagSink(w, nil)
	d.timeout = 50 * time.Millisecond
	start := time.Now()
	d.event(diagSessionOpen)
	d.event(diagCheckOKSent)
	d.close()
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("blocked writer delayed the helper by %v", elapsed)
	}
	if !d.failed() || w.Writes() != 1 {
		t.Fatalf("failed %v writes %d", d.failed(), w.Writes())
	}
}

func TestNilDiagnosticSinkIsANoOp(t *testing.T) {
	var d *diagSink
	d.event(diagSessionOpen)
	d.providerCall(diagStepGetRequest, nil, 200, time.Second, diagBranchChallenge)
	d.end(diagOutcomeOK, "", "", "", 0)
	d.close()
	if d.failed() {
		t.Fatal("disabled sink reported failure")
	}
}

type closeCounter struct{ n int }

func (c *closeCounter) Close() error { c.n++; return nil }

func TestDiagnosticSinkClosesOnce(t *testing.T) {
	c := &closeCounter{}
	d := newDiagSink(io.Discard, c)
	d.close()
	d.close()
	if c.n != 1 {
		t.Fatalf("closed %d times", c.n)
	}
}

// blockingCloser stalls in Close until released, like a hung filesystem.
type blockingCloser struct {
	release chan struct{}
	calls   int
	mu      sync.Mutex
}

func (c *blockingCloser) Close() error {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	<-c.release
	return nil
}

func TestDiagnosticSinkCloseIsBounded(t *testing.T) {
	c := &blockingCloser{release: make(chan struct{})}
	defer close(c.release)
	d := newDiagSink(io.Discard, c)
	d.timeout = 50 * time.Millisecond
	start := time.Now()
	d.close()
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("stalled close delayed exit by %v", elapsed)
	}
	d.close()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls != 1 {
		t.Fatalf("Close called %d times", c.calls)
	}
}
