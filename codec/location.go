package codec

import (
	"bytes"
	"encoding/json"
	"reflect"
	"time"
)

// Location stores an IANA timezone identifier, or null for a nil pointer.
// The host must provide timezone data; applications can import time/tzdata to
// embed it. Local and custom fixed zones are intentionally unsupported because
// a name alone cannot preserve their behavior across hosts.
//
// Encode conservatively requires the supplied location to match a freshly
// loaded canonical location. A location loaded before a timezone-data update or
// a change in its internal transition cache can be rejected; reload it first.
type Location struct{}

func (Location) Encode(v *time.Location) ([]byte, error) {
	if v == nil {
		return []byte("null"), nil
	}
	name := v.String()
	if v == time.Local || name == "" || name == "Local" {
		return nil, ErrInvalidValue
	}
	canonical, err := time.LoadLocation(name)
	if err != nil || !reflect.DeepEqual(v, canonical) {
		return nil, ErrInvalidValue
	}
	return json.Marshal(name)
}

func (Location) Decode(data []byte) (*time.Location, error) {
	if !ValidJSON(data) {
		return nil, ErrInvalidValue
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, nil
	}
	var name string
	if json.Unmarshal(data, &name) != nil || name == "" || name == "Local" {
		return nil, ErrInvalidValue
	}
	v, err := time.LoadLocation(name)
	if err != nil {
		return nil, ErrInvalidValue
	}
	return v, nil
}
