package decryptlabs

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
)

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
