package decryptlabs

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
)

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
