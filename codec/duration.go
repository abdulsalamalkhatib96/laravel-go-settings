package codec

import (
	"bytes"
	"encoding/json"
	"strconv"
	"time"
)

// Duration writes a duration as a JSON string, for example "1m30s". It also
// reads legacy JSON integer nanoseconds, preserving the representation used by
// encoding/json for time.Duration in earlier settings versions. It does not
// interpret numeric strings, floating-point numbers, exponents, or null.
// Register this codec explicitly to opt into string writes.
type Duration struct{}

func (Duration) Encode(v time.Duration) ([]byte, error) {
	return json.Marshal(v.String())
}

func (Duration) Decode(data []byte) (time.Duration, error) {
	if !ValidJSON(data) {
		return 0, ErrInvalidValue
	}
	b := bytes.TrimSpace(data)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if json.Unmarshal(b, &s) != nil {
			return 0, ErrInvalidValue
		}
		if s == "0" || s == "+0" || s == "-0" {
			return 0, ErrInvalidValue
		}
		v, err := time.ParseDuration(s)
		if err != nil {
			return 0, ErrInvalidValue
		}
		return v, nil
	}
	n, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		return 0, ErrInvalidValue
	}
	return time.Duration(n), nil
}
