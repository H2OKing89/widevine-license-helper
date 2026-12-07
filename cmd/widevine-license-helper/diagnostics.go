package main

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"time"
)

// Optional diagnostics: one private JSON Lines file per helper process in a
// directory named by diagnosticsEnv. Records carry only allowlisted event
// names and categories plus bounded numbers. They never carry protocol or
// provider data, error text, or anything else provider- or user-controlled.
const (
	diagnosticsEnv     = "WIDEVINE_HELPER_DIAGNOSTICS_DIR"
	diagSchemaVersion  = 1
	diagFilePrefix     = "widevine-helper-"
	maxDiagRecordBytes = 256
	maxDiagFileBytes   = 4096
	maxDiagRecords     = 32
	maxDiagDirEntries  = 1024
	maxDiagMillis      = int64(time.Hour / time.Millisecond)
	diagWriteTimeout   = 500 * time.Millisecond
)

// Event names.
const (
	diagSessionOpen             = "session_open"
	diagCheckOKSent             = "check_ok_sent"
	diagStartReceived           = "start_received"
	diagProviderCall            = "provider_call"
	diagLicenseRequestSent      = "license_request_sent"
	diagLicenseResponseReceived = "license_response_received"
	diagResultReady             = "result_ready"
	diagResultSent              = "result_sent"
	diagSessionEnd              = "session_end"
)

// Categorical values.
const (
	diagStepGetRequest      = "get_request"
	diagStepDecryptResponse = "decrypt_response"
	diagBranchCachedKeys    = "cached_keys"
	diagBranchChallenge     = "challenge"
	diagOutcomeOK           = "ok"
	diagOutcomeError        = "error"
	diagOutcomeSetupOnly    = "setup_only"
	diagOutcomeCancelled    = "cancelled"
	diagStageCheck          = "check"
	diagStageStart          = "start"
	diagStageConfig         = "config"
	diagStageGetRequest     = "get_request"
	diagStageLicense        = "license_response"
	diagStageDecrypt        = "decrypt_response"
	diagStageOutput         = "output"
	diagErrorStdout         = "stdout_failed"
)

func set(values ...string) map[string]bool {
	m := make(map[string]bool, len(values))
	for _, v := range values {
		m[v] = true
	}
	return m
}

var (
	diagEvents   = set(diagSessionOpen, diagCheckOKSent, diagStartReceived, diagProviderCall, diagLicenseRequestSent, diagLicenseResponseReceived, diagResultReady, diagResultSent, diagSessionEnd)
	diagSteps    = set(diagStepGetRequest, diagStepDecryptResponse)
	diagBranches = set(diagBranchCachedKeys, diagBranchChallenge)
	diagOutcomes = set(diagOutcomeOK, diagOutcomeError, diagOutcomeSetupOnly, diagOutcomeCancelled)
	diagStages   = set(diagStageCheck, diagStageStart, diagStageConfig, diagStageGetRequest, diagStageLicense, diagStageDecrypt, diagStageOutput)
	diagErrors   = set("invalid_request", "helper_configuration_error", "provider_unavailable", "provider_rejected", "invalid_provider_response", diagErrorStdout)
)

type diagRecord struct {
	V          int    `json:"v"`
	Seq        int    `json:"seq"`
	TMS        int64  `json:"t_ms"`
	Event      string `json:"event"`
	Step       string `json:"step,omitempty"`
	Branch     string `json:"branch,omitempty"`
	Outcome    string `json:"outcome,omitempty"`
	Error      string `json:"error,omitempty"`
	Stage      string `json:"stage,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
	DurationMS *int64 `json:"duration_ms,omitempty"`
}

func (r diagRecord) valid() bool {
	in := func(v string, allowed map[string]bool) bool { return v == "" || allowed[v] }
	return diagEvents[r.Event] && in(r.Step, diagSteps) && in(r.Branch, diagBranches) && in(r.Outcome, diagOutcomes) &&
		in(r.Error, diagErrors) && in(r.Stage, diagStages) && (r.HTTPStatus == 0 || (r.HTTPStatus >= 100 && r.HTTPStatus <= 599)) &&
		(r.DurationMS == nil || (*r.DurationMS >= 0 && *r.DurationMS <= maxDiagMillis))
}

func clampMillis(d time.Duration) int64 {
	ms := int64(d / time.Millisecond)
	if ms < 0 {
		return 0
	}
	if ms > maxDiagMillis {
		return maxDiagMillis
	}
	return ms
}

// diagSink writes records synchronously, each as one complete line. After
// the first invalid record, oversized record, write error, short write or
// write timeout it stops writing for the rest of the process. A file is
// complete only if it ends with a session_end record.
type diagSink struct {
	w       io.Writer
	c       io.Closer
	start   time.Time
	timeout time.Duration
	seq     int
	bytes   int
	broken  bool
	stuck   bool
	closed  bool
}

func newDiagSink(w io.Writer, c io.Closer) *diagSink {
	return &diagSink{w: w, c: c, start: time.Now(), timeout: diagWriteTimeout}
}

// openDiagnosticSink is replaced only by in-process tests.
var openDiagnosticSink = openDiagnostics

var errDiagnostics = errors.New("diagnostics unavailable")

// openDiagnostics returns nil, nil when diagnostics are disabled (variable
// unset or empty). Otherwise it creates a new file or returns an error.
func openDiagnostics(dir string) (*diagSink, error) {
	if dir == "" {
		return nil, nil
	}
	if !filepath.IsAbs(dir) {
		return nil, errDiagnostics
	}
	f, err := createDiagnosticFile(dir)
	if err != nil {
		return nil, errDiagnostics
	}
	return newDiagSink(f, f), nil
}

func (d *diagSink) failed() bool { return d != nil && d.broken }

func (d *diagSink) emit(r diagRecord) {
	if d == nil || d.broken {
		return
	}
	if !r.valid() || d.seq >= maxDiagRecords {
		d.broken = true
		return
	}
	r.V = diagSchemaVersion
	r.Seq = d.seq + 1
	r.TMS = clampMillis(time.Since(d.start))
	line, err := json.Marshal(r)
	if err != nil || len(line)+1 > maxDiagRecordBytes || d.bytes+len(line)+1 > maxDiagFileBytes {
		d.broken = true
		return
	}
	line = append(line, '\n')
	done := make(chan error, 1)
	w := d.w
	go func() {
		n, err := w.Write(line)
		if err == nil && n != len(line) {
			err = io.ErrShortWrite
		}
		done <- err
	}()
	timer := time.NewTimer(d.timeout)
	defer timer.Stop()
	select {
	case err = <-done:
	case <-timer.C:
		d.stuck = true
		err = errDiagnostics
	}
	if err != nil {
		d.broken = true
		return
	}
	d.seq++
	d.bytes += len(line)
}

func (d *diagSink) event(name string) { d.emit(diagRecord{Event: name}) }

// providerCall records one provider exchange. err is nil only after the
// helper has validated the response shape; branch is recorded only then.
func (d *diagSink) providerCall(step string, err error, status int, took time.Duration, branch string) {
	ms := clampMillis(took)
	r := diagRecord{Event: diagProviderCall, Step: step, Outcome: diagOutcomeOK, DurationMS: &ms}
	if err != nil {
		r.Outcome, r.Error = diagOutcomeError, code(err)
		if status >= 100 && status <= 599 {
			r.HTTPStatus = status
		}
	} else {
		r.Branch = branch
	}
	d.emit(r)
}

func (d *diagSink) end(outcome, errCode, stage, branch string, took time.Duration) {
	ms := clampMillis(took)
	d.emit(diagRecord{Event: diagSessionEnd, Outcome: outcome, Error: errCode, Stage: stage, Branch: branch, DurationMS: &ms})
}

func (d *diagSink) close() {
	if d == nil || d.closed {
		return
	}
	d.closed = true
	// A write that timed out may still hold the file; leave it to process exit.
	if d.c == nil || d.stuck {
		return
	}
	// close(2) can block on some filesystems; wait no longer than a write
	// may take, then let the process exit and the kernel finish the close.
	done := make(chan struct{})
	c := d.c
	go func() { _ = c.Close(); close(done) }()
	timer := time.NewTimer(d.timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}
