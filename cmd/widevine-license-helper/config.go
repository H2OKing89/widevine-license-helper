package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"

	"github.com/H2OKing89/widevine-license-helper/internal/decryptlabs"
	"github.com/H2OKing89/widevine-license-helper/internal/strictjson"
)

type config struct {
	APIKey        string `json:"api_key"`
	Scheme        string `json:"scheme"`
	Service       string `json:"service"`
	Certificate   string `json:"service_certificate_b64"`
	GetCachedKeys bool   `json:"get_cached_keys"`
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
