// Package codec provides opt-in, typed JSON codecs for setting values.
//
// Prefer a type's json.Marshaler and json.Unmarshaler methods when its JSON
// representation is already suitable. Codecs are for explicit alternative wire
// representations; they never coerce values between Go types.
package codec

import "errors"

var (
	ErrInvalidCodec   = errors.New("settings codec: invalid codec")
	ErrDuplicateCodec = errors.New("settings codec: type already registered")
	ErrInvalidValue   = errors.New("settings codec: invalid value")
	ErrTypeMismatch   = errors.New("settings codec: type mismatch")
)

// Codec encodes exactly one JSON value and decodes that representation into T.
// Implementations must be deterministic, safe for concurrent use, and must not
// mutate their input values or retain mutable references to them. Decode must
// return independently owned mutable values, not shared cached pointers/maps.
type Codec[T any] interface {
	Encode(T) ([]byte, error)
	Decode([]byte) (T, error)
}

// Adapter erases a Codec's type for schema integration. Obtain adapters through
// Registry.Lookup. Encoding rejects values that are not assignable to the
// registered type; no numeric or named-type conversion is performed.
//
// Adapters copy JSON byte buffers at the plugin boundary, validate strict JSON,
// and replace plugin errors with ErrInvalidValue to avoid disclosing secrets.
// They deliberately do not recover panics in application-provided codecs.
type Adapter interface {
	Encode(any) ([]byte, error)
	Decode([]byte) (any, error)
}
