// Package strictjson validates untrusted JSON before decoding it into structs.
package strictjson

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"
)

// MaxDepth is the depth limit used by both validation policies.
const MaxDepth = 64

// Options preserves the distinct limits used by the protocol and provider.
type Options struct {
	// UseNumber accepts numbers outside float64's range.
	UseNumber bool
	// AllowContainerAtLimit permits an empty container at depth 64.
	AllowContainerAtLimit bool
}

// Valid rejects duplicate names, case variants of recognized names, invalid
// Unicode, excess nesting and trailing values. Names apply at every depth.
func Valid(b []byte, names []string, opts Options) bool {
	if !utf8.Valid(b) || !validEscapes(b) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if opts.UseNumber {
		d.UseNumber()
	}
	var walk func(int) bool
	walk = func(depth int) bool {
		if opts.AllowContainerAtLimit && depth > MaxDepth {
			return false
		}
		v, err := d.Token()
		if err != nil {
			return false
		}
		delim, ok := v.(json.Delim)
		if !ok {
			return true
		}
		if !opts.AllowContainerAtLimit && depth >= MaxDepth {
			return false
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				v, err = d.Token()
				if err != nil {
					return false
				}
				key, ok := v.(string)
				if !ok || seen[key] {
					return false
				}
				seen[key] = true
				for _, canonical := range names {
					if key != canonical && strings.EqualFold(key, canonical) {
						return false
					}
				}
				if !walk(depth + 1) {
					return false
				}
			}
			v, err = d.Token()
			return err == nil && v == json.Delim('}')
		case '[':
			for d.More() {
				if !walk(depth + 1) {
					return false
				}
			}
			v, err = d.Token()
			return err == nil && v == json.Delim(']')
		}
		return false
	}
	if !walk(0) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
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
