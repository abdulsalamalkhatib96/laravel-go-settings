package codec

import (
	"bytes"
	"encoding/json"
	"io"
	"unicode/utf8"
)

// ValidJSON reports whether data contains exactly one unambiguous JSON value.
// It rejects invalid UTF-8, unpaired Unicode surrogate escapes, duplicate object
// keys (including equivalent escaped spellings), trailing data, and nesting
// deeper than 256 containers. Numbers are checked lexically without conversion
// through float64.
func ValidJSON(data []byte) bool {
	if !utf8.Valid(data) || !validSurrogates(data) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if !validValue(d, 0) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

// encoding/json replaces unpaired surrogate escapes with U+FFFD. Reject them
// before decoding so invalid input cannot silently become a different value.
func validSurrogates(data []byte) bool {
	inString := false
	for i := 0; i < len(data); i++ {
		if data[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || data[i] != '\\' {
			continue
		}
		i++
		if i >= len(data) {
			return false
		}
		if data[i] != 'u' {
			continue
		}
		n, ok := hexCodeUnit(data, i+1)
		if !ok {
			return false
		}
		i += 4
		if n >= 0xDC00 && n <= 0xDFFF {
			return false
		}
		if n >= 0xD800 && n <= 0xDBFF {
			if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
				return false
			}
			n, ok = hexCodeUnit(data, i+3)
			if !ok || n < 0xDC00 || n > 0xDFFF {
				return false
			}
			i += 6
		}
	}
	return true
}

func hexCodeUnit(data []byte, start int) (uint16, bool) {
	if start+4 > len(data) {
		return 0, false
	}
	var n uint16
	for _, b := range data[start : start+4] {
		n <<= 4
		switch {
		case b >= '0' && b <= '9':
			n |= uint16(b - '0')
		case b >= 'a' && b <= 'f':
			n |= uint16(b-'a') + 10
		case b >= 'A' && b <= 'F':
			n |= uint16(b-'A') + 10
		default:
			return 0, false
		}
	}
	return n, true
}

func validValue(d *json.Decoder, depth int) bool {
	token, err := d.Token()
	if err != nil {
		return false
	}
	delim, container := token.(json.Delim)
	if !container {
		return true
	}
	if depth >= 256 {
		return false
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return false
			}
			name, ok := key.(string)
			if !ok {
				return false
			}
			if _, duplicate := seen[name]; duplicate {
				return false
			}
			seen[name] = struct{}{}
			if !validValue(d, depth+1) {
				return false
			}
		}
		end, err := d.Token()
		return err == nil && end == json.Delim('}')
	case '[':
		for d.More() {
			if !validValue(d, depth+1) {
				return false
			}
		}
		end, err := d.Token()
		return err == nil && end == json.Delim(']')
	default:
		return false
	}
}
