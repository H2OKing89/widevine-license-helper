package decryptlabs

import "github.com/H2OKing89/widevine-license-helper/internal/strictjson"

const maxJSONDepth = strictjson.MaxDepth

// recognizedProviderNames are the member names whose case variants
// validateJSON rejects. Kept as one list so tests can share it.
var recognizedProviderNames = []string{"message", "message_type", "challenge", "session_id", "scheme", "cached_keys", "keys", "kid", "key", "type"}

// validateJSON bounds nesting and rejects invalid Unicode, duplicate names,
// and case-ambiguous recognized members at every object level.
func validateJSON(b []byte) error {
	if !strictjson.Valid(b, recognizedProviderNames, strictjson.Options{}) {
		return ErrResponse
	}
	return nil
}
