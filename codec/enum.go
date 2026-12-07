package codec

import (
	"bytes"
	"encoding/json"
	"reflect"
	"unicode/utf8"
)

// Scalar is a native scalar type with an exact JSON representation. Floats are
// excluded because their equality is unsuitable for a general enum allow-list.
type Scalar interface {
	~string | ~bool |
		~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

// Enum returns a codec that accepts only the supplied typed constants. The
// allow-list is copied and cannot be modified after construction. At least one
// value is required. Register rejects an empty enum.
//
// JSON types remain strict: an integer enum does not accept a numeric string,
// a fraction, or null. Native json.Marshaler/Unmarshaler methods on a named
// scalar are honored; such methods must preserve its Go value on round trips.
func Enum[T Scalar](allowed ...T) Codec[T] {
	set := make(map[T]struct{}, len(allowed))
	for _, v := range allowed {
		set[v] = struct{}{}
	}
	return enumCodec[T]{allowed: set}
}

type enumCodec[T Scalar] struct {
	allowed map[T]struct{}
}

func (c enumCodec[T]) configurationError() error {
	if len(c.allowed) == 0 {
		return ErrInvalidCodec
	}
	return nil
}

func (c enumCodec[T]) Encode(v T) ([]byte, error) {
	if err := c.configurationError(); err != nil {
		return nil, err
	}
	if _, ok := c.allowed[v]; !ok {
		return nil, ErrInvalidValue
	}
	if r := reflect.ValueOf(v); r.Kind() == reflect.String && !utf8.ValidString(r.String()) {
		return nil, ErrInvalidValue
	}
	// Decode uses &v, so keep the same method set when encoding. In particular,
	// a named scalar may implement MarshalJSON only on its pointer receiver.
	b, err := json.Marshal(&v)
	if err != nil || !ValidJSON(b) || bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return nil, ErrInvalidValue
	}
	return b, nil
}

func (c enumCodec[T]) Decode(data []byte) (T, error) {
	var zero T
	if err := c.configurationError(); err != nil {
		return zero, err
	}
	if !ValidJSON(data) || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return zero, ErrInvalidValue
	}
	var v T
	if json.Unmarshal(data, &v) != nil {
		return zero, ErrInvalidValue
	}
	if _, ok := c.allowed[v]; !ok {
		return zero, ErrInvalidValue
	}
	return v, nil
}
