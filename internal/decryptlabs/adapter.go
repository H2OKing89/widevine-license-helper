// Package decryptlabs implements a stateful provider exchange. It does not
// implement the helper protocol or verify that a key matches a selected track.
package decryptlabs

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const maxResponseBytes = 1 << 20

// Base64 values and certificate bounds are independent of the aggregate JSON
// request bound. Three base64 values can each approach 1 MiB; session and
// configuration strings can expand sixfold during JSON escaping.
const maxBase64ValueBytes = 1 << 20
const maxServiceCertificateBytes = 1 << 19
const maxProviderRequestBytes = 4 << 20
const maxJSONDepth = 64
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
func validPSSH(s string) bool {
	if !validB64(s) {
		return false
	}
	b, _ := base64.StdEncoding.DecodeString(s)
	if len(b) < 8 || string(b[4:8]) != "pssh" {
		return false
	}
	size := binary.BigEndian.Uint32(b[:4])
	header := 8
	switch size {
	case 0:
		return false // No enclosing stream exists to define the extent.
	case 1:
		if len(b) < 16 || binary.BigEndian.Uint64(b[8:16]) != uint64(len(b)) {
			return false
		}
		header = 16
	default:
		if uint64(size) != uint64(len(b)) {
			return false
		}
	}
	if len(b) < header+24 || b[header] > 1 || b[header+1] != 0 || b[header+2] != 0 || b[header+3] != 0 {
		return false
	}
	if !bytes.Equal(b[header+4:header+20], []byte{0xed, 0xef, 0x8b, 0xa9, 0x79, 0xd6, 0x4a, 0xce, 0xa3, 0xc8, 0x27, 0xdc, 0xd5, 0x1d, 0x21, 0xed}) {
		return false
	}
	pos := header + 20
	if b[header] == 1 {
		if len(b)-pos < 8 {
			return false
		}
		count := uint64(binary.BigEndian.Uint32(b[pos : pos+4]))
		pos += 4
		if count > uint64((len(b)-pos-4)/16) {
			return false
		}
		pos += int(count) * 16
	}
	return len(b)-pos >= 4 && uint64(binary.BigEndian.Uint32(b[pos:pos+4])) == uint64(len(b)-pos-4)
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
func (a *Adapter) post(ctx context.Context, path string, body any, out any) error {
	data, err := json.Marshal(body)
	if err != nil || len(data) > maxProviderRequestBytes {
		return ErrRequest
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+path, bytes.NewReader(data))
	if err != nil {
		return ErrRequest
	}
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("decrypt-labs-api-key", a.config.APIKey)
	a.setLastStatus(0)
	resp, err := a.client.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer func() { _ = resp.Body.Close() }() // response is read fully or discarded
	if resp.StatusCode != http.StatusOK {
		a.setLastStatus(resp.StatusCode)
		return statusError(resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return ErrUnavailable
	}
	if len(b) > maxResponseBytes || validateJSON(b) != nil || json.Unmarshal(b, out) != nil {
		return ErrResponse
	}
	return nil
}

func (a *Adapter) setLastStatus(status int) { a.mu.Lock(); a.lastStatus = status; a.mu.Unlock() }

// LastHTTPStatus returns the numeric HTTP status of the most recent provider
// call if it was not 200, and 0 after a 200 response, a transport failure or
// before any call. Returned errors stay the fixed sentinels above.
func (a *Adapter) LastHTTPStatus() int { a.mu.Lock(); defer a.mu.Unlock(); return a.lastStatus }

// statusError classifies a non-200 provider status. Only 401, which
// specifically identifies missing or invalid credentials, points at helper
// configuration; a bare 403 is a provider refusal. Timeouts and rate limits
// are transient.
func statusError(status int) error {
	switch {
	case status == http.StatusUnauthorized:
		return ErrConfiguration
	case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests:
		return ErrUnavailable
	case status >= 400 && status < 500:
		return ErrRejected
	default:
		return ErrUnavailable
	}
}

// validHeaderValue accepts only visible ASCII, space and tab, so a malformed
// credential is reported as configuration rather than a transport failure.
func validHeaderValue(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < 0x20 && c != '\t') || c > 0x7e {
			return false
		}
	}
	return true
}

func hexDecode(s string) ([]byte, error) { return hex.DecodeString(s) }
func parseKeys(raw json.RawMessage) ([]Key, error) {
	type pair struct {
		KID  string          `json:"kid"`
		Key  string          `json:"key"`
		Type json.RawMessage `json:"type"`
	}
	var pairs []pair
	if len(raw) == 0 || validateJSON(raw) != nil {
		return nil, ErrResponse
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil, ErrResponse
		}
		lines := strings.Split(s, "\n")
		var nonempty []string
		for _, line := range lines {
			if line = strings.TrimSpace(line); line != "" {
				nonempty = append(nonempty, line)
			}
		}
		for _, line := range nonempty {
			if strings.HasPrefix(line, "--key ") {
				line = strings.TrimSpace(strings.TrimPrefix(line, "--key "))
			} else if len(nonempty) != 1 {
				return nil, ErrResponse
			}
			parts := strings.Split(line, ":")
			if len(parts) != 2 {
				return nil, ErrResponse
			}
			pairs = append(pairs, pair{KID: strings.TrimSpace(parts[0]), Key: strings.TrimSpace(parts[1])})
		}
	} else if json.Unmarshal(raw, &pairs) != nil {
		return nil, ErrResponse
	}
	if len(pairs) == 0 {
		return nil, ErrResponse
	}
	result := make([]Key, 0, len(pairs))
	seen := map[string]string{}
	for _, p := range pairs {
		if len(p.Type) != 0 {
			var typ string
			if string(p.Type) == "null" || json.Unmarshal(p.Type, &typ) != nil || typ != "CONTENT" {
				return nil, ErrResponse
			}
		}
		kid, e := hex.DecodeString(p.KID)
		if e != nil || len(kid) != 16 {
			return nil, ErrResponse
		}
		key, e := hex.DecodeString(p.Key)
		if e != nil || len(key) != 16 {
			return nil, ErrResponse
		}
		id := base64.StdEncoding.EncodeToString(kid)
		value := base64.StdEncoding.EncodeToString(key)
		if old, ok := seen[id]; ok {
			if old != value {
				return nil, ErrResponse
			}
			continue
		}
		seen[id] = value
		result = append(result, Key{id, value})
	}
	return result, nil
}

// validateJSON bounds nesting and rejects invalid Unicode, duplicate names,
// and case-ambiguous recognized members at every object level.
func validateJSON(b []byte) error {
	if !validJSONUnicode(b) {
		return ErrResponse
	}
	d := json.NewDecoder(bytes.NewReader(b))
	var walk func(int) error
	sensitive := map[string]bool{"message": true, "message_type": true, "challenge": true, "session_id": true, "scheme": true, "cached_keys": true, "keys": true, "kid": true, "key": true, "type": true}
	walk = func(depth int) error {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		if depth >= maxJSONDepth {
			return ErrResponse
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				t, e := d.Token()
				if e != nil {
					return e
				}
				name, ok := t.(string)
				if !ok {
					return ErrResponse
				}
				if seen[name] {
					return ErrResponse
				}
				seen[name] = true
				for canonical := range sensitive {
					if strings.EqualFold(name, canonical) {
						if name != canonical {
							return ErrResponse
						}
						break
					}
				}
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
			_, err = d.Token()
			return err
		case '[':
			for d.More() {
				if err = walk(depth + 1); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		}
		return ErrResponse
	}
	if err := walk(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return ErrResponse
	}
	return nil
}

// encoding/json replaces invalid UTF-8 and unpaired surrogate escapes. Reject
// them before decoding so validation never accepts a changed provider value.
func validJSONUnicode(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	inString := false
	for i := 0; i < len(b); i++ {
		if !inString {
			if b[i] == '"' {
				inString = true
			}
			continue
		}
		if b[i] == '"' {
			inString = false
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
			continue // The JSON decoder checks the other escapes.
		}
		code, ok := jsonHex4(b[i+1:])
		if !ok {
			return false
		}
		i += 4
		if code >= 0xdc00 && code <= 0xdfff {
			return false
		}
		if code >= 0xd800 && code <= 0xdbff {
			if i+6 >= len(b) || b[i+1] != '\\' || b[i+2] != 'u' {
				return false
			}
			low, ok := jsonHex4(b[i+3:])
			if !ok || low < 0xdc00 || low > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return true
}

func jsonHex4(b []byte) (uint16, bool) {
	if len(b) < 4 {
		return 0, false
	}
	var value uint16
	for _, c := range b[:4] {
		value <<= 4
		switch {
		case c >= '0' && c <= '9':
			value |= uint16(c - '0')
		case c >= 'a' && c <= 'f':
			value |= uint16(c-'a') + 10
		case c >= 'A' && c <= 'F':
			value |= uint16(c-'A') + 10
		default:
			return 0, false
		}
	}
	return value, true
}
func matchingScheme(raw json.RawMessage, expected string) bool {
	if len(raw) == 0 {
		return true
	}
	var scheme string
	return string(raw) != "null" && json.Unmarshal(raw, &scheme) == nil && scheme == expected
}

// ValidPSSH reports whether s is a canonical base64-encoded complete Widevine
// PSSH box accepted by this adapter, without contacting the provider.
func ValidPSSH(s string) bool { return validPSSH(s) }
