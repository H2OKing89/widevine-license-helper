package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/H2OKing89/widevine-license-helper/internal/decryptlabs"
	"github.com/H2OKing89/widevine-license-helper/internal/transport"
)

// options configures one helper session. The zero value of the optional
// fields selects production behavior; tests set them to inject a provider
// transport or a diagnostics sink.
type options struct {
	supported         bool // whether this platform can load configuration safely
	providerTransport http.RoundTripper
	openDiagnostics   func(string) (*diagSink, error)
}

type session struct {
	reader *transport.Reader
	writer *transport.Writer
	opts   options
	diag   *diagSink
	began  time.Time
}

// runSession handles one session: a check, then at most one provider exchange.
// It returns the process exit status.
func runSession(in io.Reader, out io.Writer, opts options) int {
	if opts.openDiagnostics == nil {
		opts.openDiagnostics = openDiagnostics
	}
	s := &session{reader: transport.NewReader(in), writer: transport.NewWriter(out), opts: opts, began: time.Now()}
	done, status := s.handleCheck()
	if done {
		return status
	}
	defer s.diag.close()
	return s.handleStart()
}

func (s *session) fail(code string) int {
	// Exit unsuccessfully whether or not the error frame could be written.
	_ = s.writer.WriteObject(response{Version: 1, Message: "error", ErrorCode: code})
	return 1
}

func (s *session) failAt(stage, code string) int {
	// Record diagnostics before the terminal frame so the bridge cannot drop them.
	s.diag.end(diagOutcomeError, code, stage, "", time.Since(s.began))
	return s.fail(code)
}

func (s *session) outputFailed(stage string) int {
	s.diag.end(diagOutcomeError, diagErrorStdout, stage, "", time.Since(s.began))
	return 1
}

// deliver records result_ready before the terminal frame, and result_sent only
// after its successful write.
func (s *session) deliver(v response, branch string) int {
	if s.writer.Validate(v) != nil {
		return s.failAt(diagStageOutput, "invalid_provider_response")
	}
	s.diag.emit(diagRecord{Event: diagResultReady, Branch: branch})
	if s.writer.WriteObject(v) != nil {
		return s.outputFailed(diagStageOutput)
	}
	s.diag.emit(diagRecord{Event: diagResultSent, Branch: branch})
	s.diag.end(diagOutcomeOK, "", "", branch, time.Since(s.began))
	return 0
}

func (s *session) read() (request, error) {
	b, e := s.reader.ReadObject()
	if e != nil {
		return request{}, e
	}
	var r request
	if !safeJSON(b) || json.Unmarshal(b, &r) != nil || r.Version != 1 || r.Message == "" || len(r.Data) == 0 || bytes.Equal(bytes.TrimSpace(r.Data), []byte("null")) || bytes.TrimSpace(r.Data)[0] != '{' {
		return request{}, transport.ErrInvalid
	}
	return r, nil
}

func (s *session) handleCheck() (done bool, status int) {
	r, e := s.read()
	if errors.Is(e, io.EOF) {
		return true, 0
	}
	if e != nil {
		return true, s.fail("invalid_request")
	}
	var check struct {
		API string `json:"api"`
	}
	if r.Message != "check" || json.Unmarshal(r.Data, &check) != nil || check.API != "widevine" {
		return true, s.fail("invalid_request")
	}
	if !s.opts.supported {
		return true, s.fail("helper_configuration_error")
	}
	// Enabled but unusable diagnostics fail closed before configuration or provider access.
	s.diag, e = s.opts.openDiagnostics(os.Getenv(diagnosticsEnv))
	if e != nil {
		return true, s.fail("helper_configuration_error")
	}
	s.diag.event(diagSessionOpen)
	if s.writer.WriteObject(response{Version: 1, Message: "check_ok", Data: map[string]any{"api": "widevine", "contract": 1, "capabilities": []string{"cache"}}}) != nil {
		status := s.outputFailed(diagStageCheck)
		s.diag.close()
		return true, status
	}
	s.diag.event(diagCheckOKSent)
	return false, 0
}

func (s *session) handleStart() int {
	r, e := s.read()
	if errors.Is(e, io.EOF) {
		s.diag.end(diagOutcomeSetupOnly, "", "", "", time.Since(s.began))
		return 0
	}
	if e != nil {
		return s.failAt(diagStageStart, "invalid_request")
	}
	var start struct {
		ASIN string `json:"asin"`
		PSSH string `json:"pssh_b64"`
	}
	if r.Message != "widevine_start" || json.Unmarshal(r.Data, &start) != nil || strings.TrimSpace(start.ASIN) == "" || len(start.ASIN) > 256 || !decryptlabs.ValidPSSH(start.PSSH) {
		return s.failAt(diagStageStart, "invalid_request")
	}
	s.diag.event(diagStartReceived)
	cfg, e := loadConfig()
	if e != nil {
		return s.failAt(diagStageConfig, "helper_configuration_error")
	}
	a, e := decryptlabs.New(cfg, s.opts.providerTransport)
	if e != nil {
		return s.failAt(diagStageConfig, code(e))
	}
	called := time.Now()
	result, e := a.Start(context.Background(), start.PSSH)
	took := time.Since(called)
	// The branch comes from the validated response, not the requested cache setting.
	branch := diagBranchChallenge
	if e == nil && result.ChallengeB64 == "" {
		branch = diagBranchCachedKeys
		if !validKeys(result.Keys) {
			e = decryptlabs.ErrResponse
		}
	} else if e == nil && (len(result.Keys) != 0 || !validBase64(result.ChallengeB64, 0)) {
		e = decryptlabs.ErrResponse
	}
	s.diag.providerCall(diagStepGetRequest, e, a.LastHTTPStatus(), took, branch)
	if e != nil {
		return s.failAt(diagStageGetRequest, code(e))
	}
	if branch == diagBranchCachedKeys {
		return s.deliver(response{Version: 1, Message: "cached_keys", Data: map[string]any{"keys": result.Keys}}, branch)
	}
	e = s.writer.WriteObject(response{Version: 1, Message: "license_request", Data: map[string]any{"challenge_b64": result.ChallengeB64}})
	if errors.Is(e, transport.ErrTooLong) || errors.Is(e, transport.ErrInvalid) {
		return s.failAt(diagStageOutput, "invalid_provider_response")
	}
	if e != nil {
		return s.outputFailed(diagStageOutput)
	}
	s.diag.event(diagLicenseRequestSent)
	return s.handleLicense(a, branch)
}

func (s *session) handleLicense(a *decryptlabs.Adapter, branch string) int {
	r, e := s.read()
	if errors.Is(e, io.EOF) {
		// EOF after the license request is a clean bridge cancellation.
		s.diag.end(diagOutcomeCancelled, "", "", "", time.Since(s.began))
		return 0
	}
	if e != nil {
		return s.failAt(diagStageLicense, "invalid_request")
	}
	var license struct {
		License string `json:"license_b64"`
	}
	if r.Message != "license_response" || json.Unmarshal(r.Data, &license) != nil || !validBase64(license.License, 0) {
		return s.failAt(diagStageLicense, "invalid_request")
	}
	s.diag.event(diagLicenseResponseReceived)
	called := time.Now()
	keys, e := a.Finish(context.Background(), license.License)
	took := time.Since(called)
	if e == nil && !validKeys(keys) {
		e = decryptlabs.ErrResponse
	}
	s.diag.providerCall(diagStepDecryptResponse, e, a.LastHTTPStatus(), took, "")
	if e != nil {
		return s.failAt(diagStageDecrypt, code(e))
	}
	return s.deliver(response{Version: 1, Message: "keys", Data: map[string]any{"keys": keys}}, branch)
}
