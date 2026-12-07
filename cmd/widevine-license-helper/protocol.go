package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/H2OKing89/widevine-license-helper/internal/decryptlabs"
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
