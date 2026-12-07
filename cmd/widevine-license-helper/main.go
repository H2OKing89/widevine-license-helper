package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/H2OKing89/widevine-license-helper/internal/decryptlabs"
	"github.com/H2OKing89/widevine-license-helper/internal/strictjson"
	"github.com/H2OKing89/widevine-license-helper/internal/transport"
)

type request struct {
	Version int             `json:"version"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}
type response struct {
	Version   int    `json:"version"`
	Message   string `json:"message"`
	Data      any    `json:"data,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
}
type config struct {
	APIKey        string `json:"api_key"`
	Scheme        string `json:"scheme"`
	Service       string `json:"service"`
	Certificate   string `json:"service_certificate_b64"`
	GetCachedKeys bool   `json:"get_cached_keys"`
}

func main()                               { os.Exit(run(os.Stdin, os.Stdout)) }
func run(in io.Reader, out io.Writer) int { return runForPlatform(in, out, runtime.GOOS == "linux") }

type sessionDeps struct {
	providerTransport http.RoundTripper
	openDiagnostics   func(string) (*diagSink, error)
}

type session struct {
	reader    *transport.Reader
	writer    *transport.Writer
	supported bool
	deps      sessionDeps
	diag      *diagSink
	began     time.Time
}

func runForPlatform(in io.Reader, out io.Writer, supported bool) int {
	return runWithDeps(in, out, supported, sessionDeps{openDiagnostics: openDiagnostics})
}

func runWithDeps(in io.Reader, out io.Writer, supported bool, deps sessionDeps) int {
	s := &session{reader: transport.NewReader(in), writer: transport.NewWriter(out), supported: supported, deps: deps, began: time.Now()}
	if deps.openDiagnostics == nil {
		s.deps.openDiagnostics = openDiagnostics
	}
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
	if !s.supported {
		return true, s.fail("helper_configuration_error")
	}
	// Enabled but unusable diagnostics fail closed before configuration or provider access.
	s.diag, e = s.deps.openDiagnostics(os.Getenv(diagnosticsEnv))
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
	a, e := decryptlabs.New(cfg, s.deps.providerTransport)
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
func code(e error) string {
	switch {
	case errors.Is(e, decryptlabs.ErrConfiguration):
		return "helper_configuration_error"
	case errors.Is(e, decryptlabs.ErrRequest):
		return "invalid_request"
	case errors.Is(e, decryptlabs.ErrUnavailable):
		return "provider_unavailable"
	case errors.Is(e, decryptlabs.ErrRejected):
		return "provider_rejected"
	default:
		return "invalid_provider_response"
	}
}
func validBase64(s string, size int) bool {
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	return e == nil && len(b) > 0 && (size == 0 || len(b) == size) && base64.StdEncoding.EncodeToString(b) == s
}
func validKeys(keys []decryptlabs.Key) bool {
	if len(keys) == 0 {
		return false
	}
	seen := make(map[string]string, len(keys))
	for _, k := range keys {
		if !validBase64(k.KIDB64, 16) || !validBase64(k.KeyB64, 16) {
			return false
		}
		if old, ok := seen[k.KIDB64]; ok && old != k.KeyB64 {
			return false
		}
		seen[k.KIDB64] = k.KeyB64
	}
	return true
}
func loadConfig() (decryptlabs.Config, error) {
	bad := func() (decryptlabs.Config, error) { return decryptlabs.Config{}, decryptlabs.ErrConfiguration }
	path := os.Getenv("WIDEVINE_HELPER_CONFIG")
	if path == "" {
		return bad()
	}
	f, e := openConfig(path)
	if e != nil {
		return bad()
	}
	defer func() { _ = f.Close() }() // read-only configuration file
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil || len(b) > 65536 || !safeJSON(b) {
		return bad()
	}
	var c config
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || !validBase64(c.Certificate, 0) {
		return bad()
	}
	switch c.Scheme {
	case "ChromeCDM", "L3", "Widevine", "L1", "L2":
	default:
		return bad()
	}
	return decryptlabs.Config{APIKey: c.APIKey, Scheme: c.Scheme, Service: c.Service, ServiceCertificate: c.Certificate, GetCachedKeys: c.GetCachedKeys}, nil
}

// recognizedFrameNames are the protocol and config member names whose case
// variants safeJSON rejects. Kept as one list so tests can share it.
var recognizedFrameNames = []string{"version", "message", "data", "api", "asin", "pssh_b64", "license_b64", "api_key", "scheme", "service", "service_certificate_b64", "get_cached_keys"}

// Reject duplicate member names, case variants of protocol/config members,
// invalid Unicode and pathological nesting before using encoding/json.
func safeJSON(b []byte) bool {
	return strictjson.Valid(b, recognizedFrameNames, strictjson.Options{UseNumber: true, AllowContainerAtLimit: true})
}
