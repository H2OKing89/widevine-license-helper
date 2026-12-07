// Package decryptlabs implements a stateful provider exchange. It does not
// implement the helper protocol or verify that a key matches a selected track.
package decryptlabs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

const maxResponseBytes = 1 << 20

// Base64 values and certificate bounds are independent of the aggregate JSON
// request bound. Three base64 values can each approach 1 MiB; session and
// configuration strings can expand sixfold during JSON escaping.
const maxBase64ValueBytes = 1 << 20
const maxServiceCertificateBytes = 1 << 19
const maxProviderRequestBytes = 4 << 20
const endpoint = "https://keyxtractor.decryptlabs.com"

// Errors contain only safe, fixed messages and can be mapped to helper codes.
var (
	ErrConfiguration = errors.New("helper_configuration_error")
	ErrRequest       = errors.New("invalid_request")
	ErrUnavailable   = errors.New("provider_unavailable")
	ErrRejected      = errors.New("provider_rejected")
	ErrResponse      = errors.New("invalid_provider_response")
)

type Config struct {
	APIKey, Scheme, Service, ServiceCertificate string
	GetCachedKeys                               bool
}
type Key struct {
	KIDB64 string `json:"kid_b64"`
	KeyB64 string `json:"key_b64"`
}
type Result struct {
	ChallengeB64 string
	Keys         []Key
}
type Adapter struct {
	config  Config
	client  *http.Client
	pending *session
	mu      sync.Mutex
	busy    bool
	started bool
	// lastStatus is the most recent non-200 provider HTTP status, or 0.
	lastStatus int
}
type session struct{ initData, challenge, id string }

// New builds an adapter. A nil transport uses the standard HTTP transport;
// injection enables offline fixtures. Each adapter handles a single session.
func New(c Config, transport http.RoundTripper) (*Adapter, error) {
	if strings.TrimSpace(c.APIKey) == "" || strings.TrimSpace(c.Scheme) == "" || len(c.APIKey) > 4096 || len(c.Scheme) > 128 || len(c.Service) > 4096 || len(c.ServiceCertificate) > maxServiceCertificateBytes || !validHeaderValue(c.APIKey) {
		return nil, ErrConfiguration
	}
	if c.ServiceCertificate != "" && !validB64(c.ServiceCertificate) {
		return nil, ErrConfiguration
	}
	if (c.Scheme == "L1" || c.Scheme == "L2") && (c.Service == "" || c.ServiceCertificate == "") {
		return nil, ErrConfiguration
	}
	if transport == nil {
		transport = &http.Transport{ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: 90 * time.Second, MaxIdleConns: 100, ExpectContinueTimeout: time.Second}
	}
	return &Adapter{config: c, client: &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func validB64(s string) bool {
	if s == "" || len(s) > maxBase64ValueBytes || strings.ContainsAny(s, "\r\n \t") {
		return false
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	return e == nil && len(b) > 0 && base64.StdEncoding.EncodeToString(b) == s
}
func (a *Adapter) Start(ctx context.Context, pssh string) (Result, error) {
	a.mu.Lock()
	if a.busy {
		a.mu.Unlock()
		return Result{}, ErrRequest
	}
	if a.started {
		a.pending = nil
		a.mu.Unlock()
		return Result{}, ErrRequest
	}
	a.started = true
	if !validPSSH(pssh) {
		a.mu.Unlock()
		return Result{}, ErrRequest
	}
	a.busy = true
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.busy = false; a.mu.Unlock() }()
	req := map[string]any{"scheme": a.config.Scheme, "init_data": pssh, "get_cached_keys_if_exists": a.config.GetCachedKeys}
	if a.config.Service != "" {
		req["service"] = a.config.Service
	}
	if a.config.ServiceCertificate != "" {
		req["service_certificate"] = a.config.ServiceCertificate
	}
	var out struct {
		Message   string          `json:"message"`
		Type      string          `json:"message_type"`
		Challenge json.RawMessage `json:"challenge"`
		ExtraKeys json.RawMessage `json:"keys"`
		Session   json.RawMessage `json:"session_id"`
		Scheme    json.RawMessage `json:"scheme"`
		Cached    json.RawMessage `json:"cached_keys"`
	}
	if err := a.post(ctx, "/get-request", req, &out); err != nil {
		return Result{}, err
	}
	if out.Message == "failed" {
		return Result{}, ErrRejected
	}
	if out.Message != "success" || !matchingScheme(out.Scheme, a.config.Scheme) || len(out.ExtraKeys) != 0 {
		return Result{}, ErrResponse
	}
	switch out.Type {
	case "cached-keys":
		if len(out.Challenge) != 0 || len(out.Session) != 0 {
			return Result{}, ErrResponse
		}
		keys, err := parseKeys(out.Cached)
		if err != nil {
			return Result{}, err
		}
		return Result{Keys: keys}, nil
	case "license-request":
		var challenge, sessionID string
		if len(out.Cached) != 0 || json.Unmarshal(out.Challenge, &challenge) != nil || json.Unmarshal(out.Session, &sessionID) != nil || !validB64(challenge) || sessionID == "" || len(sessionID) > 4096 {
			return Result{}, ErrResponse
		}
		a.mu.Lock()
		a.pending = &session{pssh, challenge, sessionID}
		a.mu.Unlock()
		return Result{ChallengeB64: challenge}, nil
	default:
		return Result{}, ErrResponse
	}
}
func (a *Adapter) Finish(ctx context.Context, license string) ([]Key, error) {
	a.mu.Lock()
	if a.busy {
		a.mu.Unlock()
		return nil, ErrRequest
	}
	if a.pending == nil {
		a.started = true
		a.mu.Unlock()
		return nil, ErrRequest
	}
	s := a.pending
	a.pending = nil
	if !validB64(license) {
		a.mu.Unlock()
		return nil, ErrRequest
	}
	a.busy = true
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.busy = false; a.mu.Unlock() }()
	req := map[string]string{"scheme": a.config.Scheme, "session_id": s.id, "init_data": s.initData, "license_request": s.challenge, "license_response": license}
	var out struct {
		Message   string          `json:"message"`
		Scheme    json.RawMessage `json:"scheme"`
		Challenge json.RawMessage `json:"challenge"`
		Session   json.RawMessage `json:"session_id"`
		Cached    json.RawMessage `json:"cached_keys"`
		Type      json.RawMessage `json:"message_type"`
		Keys      json.RawMessage `json:"keys"`
	}
	if err := a.post(ctx, "/decrypt-response", req, &out); err != nil {
		return nil, err
	}
	if out.Message == "failed" {
		return nil, ErrRejected
	}
	if out.Message != "success" || !matchingScheme(out.Scheme, a.config.Scheme) || len(out.Challenge) != 0 || len(out.Session) != 0 || len(out.Cached) != 0 || len(out.Type) != 0 {
		return nil, ErrResponse
	}
	return parseKeys(out.Keys)
}
func matchingScheme(raw json.RawMessage, expected string) bool {
	if len(raw) == 0 {
		return true
	}
	var scheme string
	return string(raw) != "null" && json.Unmarshal(raw, &scheme) == nil && scheme == expected
}
