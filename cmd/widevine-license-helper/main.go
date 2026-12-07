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
	"unicode/utf8"

	"github.com/H2OKing89/widevine-license-helper/internal/decryptlabs"
	"github.com/H2OKing89/widevine-license-helper/internal/transport"
)

// Only tests replace this transport, in a separate test binary.
var providerTransport http.RoundTripper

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
func runForPlatform(in io.Reader, out io.Writer, supported bool) int {
	began := time.Now()
	reader := transport.NewReader(in)
	writer := transport.NewWriter(out)
	var diag *diagSink // nil, and every record a no-op, unless enabled
	fail := func(code string) int {
		// Exit unsuccessfully whether or not the error frame could be written.
		_ = writer.WriteObject(response{Version: 1, Message: "error", ErrorCode: code})
		return 1
	}
	// Diagnostics are recorded before the protocol frame, so the bridge
	// stopping the helper right after a terminal frame cannot drop them.
	failAt := func(stage, code string) int {
		diag.end(diagOutcomeError, code, stage, "", time.Since(began))
		return fail(code)
	}
	outputFailed := func(stage string) int {
		diag.end(diagOutcomeError, diagErrorStdout, stage, "", time.Since(began))
		return 1
	}
	send := func(v response) error { return writer.WriteObject(v) }
	// deliver writes a terminal key frame. result_ready is recorded once the
	// frame is known to be writable but before it is written, so it survives
	// a bridge that stops the helper as soon as it has the keys; result_sent
	// and session_end confirm the write and are recorded only after it.
	deliver := func(v response, branch string) int {
		if writer.Validate(v) != nil {
			return failAt(diagStageOutput, "invalid_provider_response")
		}
		diag.emit(diagRecord{Event: diagResultReady, Branch: branch})
		if send(v) != nil {
			return outputFailed(diagStageOutput)
		}
		diag.emit(diagRecord{Event: diagResultSent, Branch: branch})
		diag.end(diagOutcomeOK, "", "", branch, time.Since(began))
		return 0
	}
	read := func() (request, error) {
		b, e := reader.ReadObject()
		if e != nil {
			return request{}, e
		}
		var r request
		if !safeJSON(b) || json.Unmarshal(b, &r) != nil || r.Version != 1 || r.Message == "" || len(r.Data) == 0 || bytes.Equal(bytes.TrimSpace(r.Data), []byte("null")) || bytes.TrimSpace(r.Data)[0] != '{' {
			return request{}, transport.ErrInvalid
		}
		return r, nil
	}
	r, e := read()
	if errors.Is(e, io.EOF) {
		return 0
	}
	if e != nil {
		return fail("invalid_request")
	}
	var check struct {
		API string `json:"api"`
	}
	if r.Message != "check" || json.Unmarshal(r.Data, &check) != nil || check.API != "widevine" {
		return fail("invalid_request")
	}
	if !supported {
		return fail("helper_configuration_error")
	}
	// Enabled but unusable diagnostics fail closed here, during the setup
	// check, before any configuration is read or provider contacted.
	diag, e = openDiagnosticSink(os.Getenv(diagnosticsEnv))
	if e != nil {
		return fail("helper_configuration_error")
	}
	defer diag.close()
	diag.event(diagSessionOpen)
	if send(response{Version: 1, Message: "check_ok", Data: map[string]any{"api": "widevine", "contract": 1, "capabilities": []string{"cache"}}}) != nil {
		return outputFailed(diagStageCheck)
	}
	diag.event(diagCheckOKSent)
	r, e = read()
	if errors.Is(e, io.EOF) {
		diag.end(diagOutcomeSetupOnly, "", "", "", time.Since(began))
		return 0
	}
	if e != nil {
		return failAt(diagStageStart, "invalid_request")
	}
	var start struct {
		ASIN string `json:"asin"`
		PSSH string `json:"pssh_b64"`
	}
	if r.Message != "widevine_start" || json.Unmarshal(r.Data, &start) != nil || strings.TrimSpace(start.ASIN) == "" || len(start.ASIN) > 256 || !decryptlabs.ValidPSSH(start.PSSH) {
		return failAt(diagStageStart, "invalid_request")
	}
	diag.event(diagStartReceived)
	cfg, e := loadConfig()
	if e != nil {
		return failAt(diagStageConfig, "helper_configuration_error")
	}
	a, e := decryptlabs.New(cfg, providerTransport)
	if e != nil {
		return failAt(diagStageConfig, code(e))
	}
	called := time.Now()
	result, e := a.Start(context.Background(), start.PSSH)
	took := time.Since(called)
	// The branch is taken from the validated response, never from the
	// requested cache setting.
	branch := diagBranchChallenge
	if e == nil && result.ChallengeB64 == "" {
		branch = diagBranchCachedKeys
		if !validKeys(result.Keys) {
			e = decryptlabs.ErrResponse
		}
	} else if e == nil && (len(result.Keys) != 0 || !validBase64(result.ChallengeB64, 0)) {
		e = decryptlabs.ErrResponse
	}
	diag.providerCall(diagStepGetRequest, e, a.LastHTTPStatus(), took, branch)
	if e != nil {
		return failAt(diagStageGetRequest, code(e))
	}
	if branch == diagBranchCachedKeys {
		return deliver(response{Version: 1, Message: "cached_keys", Data: map[string]any{"keys": result.Keys}}, branch)
	}
	e = send(response{Version: 1, Message: "license_request", Data: map[string]any{"challenge_b64": result.ChallengeB64}})
	if errors.Is(e, transport.ErrTooLong) || errors.Is(e, transport.ErrInvalid) {
		return failAt(diagStageOutput, "invalid_provider_response")
	}
	if e != nil {
		return outputFailed(diagStageOutput)
	}
	diag.event(diagLicenseRequestSent)
	r, e = read()
	if errors.Is(e, io.EOF) {
		// The bridge cancelled the session, e.g. because Audible declined the
		// license request. EOF is a clean shutdown under the shared contract.
		diag.end(diagOutcomeCancelled, "", "", "", time.Since(began))
		return 0
	}
	if e != nil {
		return failAt(diagStageLicense, "invalid_request")
	}
	var license struct {
		License string `json:"license_b64"`
	}
	if r.Message != "license_response" || json.Unmarshal(r.Data, &license) != nil || !validBase64(license.License, 0) {
		return failAt(diagStageLicense, "invalid_request")
	}
	diag.event(diagLicenseResponseReceived)
	called = time.Now()
	keys, e := a.Finish(context.Background(), license.License)
	took = time.Since(called)
	if e == nil && !validKeys(keys) {
		e = decryptlabs.ErrResponse
	}
	diag.providerCall(diagStepDecryptResponse, e, a.LastHTTPStatus(), took, "")
	if e != nil {
		return failAt(diagStageDecrypt, code(e))
	}
	return deliver(response{Version: 1, Message: "keys", Data: map[string]any{"keys": keys}}, branch)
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

// Reject duplicate member names, case variants of protocol/config members,
// invalid Unicode and pathological nesting before using encoding/json.
func safeJSON(b []byte) bool {
	if !utf8.Valid(b) || !validEscapes(b) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	names := map[string]bool{}
	for _, s := range []string{"version", "message", "data", "api", "asin", "pssh_b64", "license_b64", "api_key", "scheme", "service", "service_certificate_b64", "get_cached_keys"} {
		names[s] = true
	}
	var walk func(int) bool
	walk = func(depth int) bool {
		if depth > 64 {
			return false
		}
		v, e := d.Token()
		if e != nil {
			return false
		}
		delim, ok := v.(json.Delim)
		if !ok {
			return true
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				v, e = d.Token()
				if e != nil {
					return false
				}
				key, ok := v.(string)
				if !ok || seen[key] {
					return false
				}
				seen[key] = true
				for canonical := range names {
					if key != canonical && strings.EqualFold(key, canonical) {
						return false
					}
				}
				if !walk(depth + 1) {
					return false
				}
			}
			v, e = d.Token()
			return e == nil && v == json.Delim('}')
		case '[':
			for d.More() {
				if !walk(depth + 1) {
					return false
				}
			}
			v, e = d.Token()
			return e == nil && v == json.Delim(']')
		}
		return false
	}
	if !walk(0) {
		return false
	}
	_, e := d.Token()
	return e == io.EOF
}
func validEscapes(b []byte) bool {
	in := false
	for i := 0; i < len(b); i++ {
		if !in {
			if b[i] == '"' {
				in = true
			}
			continue
		}
		if b[i] == '"' {
			in = false
			continue
		}
		if b[i] != '\\' {
			continue
		}
		i++
		if i >= len(b) {
			return false
		}
		if b[i] != 'u' {
			continue
		}
		c, ok := hex4(b[i+1:])
		if !ok {
			return false
		}
		i += 4
		if c >= 0xdc00 && c <= 0xdfff {
			return false
		}
		if c >= 0xd800 && c <= 0xdbff {
			if i+6 >= len(b) || b[i+1] != '\\' || b[i+2] != 'u' {
				return false
			}
			low, ok := hex4(b[i+3:])
			if !ok || low < 0xdc00 || low > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return true
}
func hex4(b []byte) (uint16, bool) {
	if len(b) < 4 {
		return 0, false
	}
	var n uint16
	for _, c := range b[:4] {
		n <<= 4
		switch {
		case c >= '0' && c <= '9':
			n += uint16(c - '0')
		case c >= 'a' && c <= 'f':
			n += uint16(c - 'a' + 10)
		case c >= 'A' && c <= 'F':
			n += uint16(c - 'A' + 10)
		default:
			return 0, false
		}
	}
	return n, true
}
