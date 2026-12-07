package codec

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

// Text builds a codec that serializes T as a JSON string. It is suitable for
// exact decimal, UUID, and other library types without imposing dependencies
// on the settings package. The supplied functions decide the accepted textual
// representation and must be deterministic and safe for concurrent use.
// A nil function is invalid and Register will reject the resulting codec.
// Formatter and parser errors are replaced with ErrInvalidValue.
func Text[T any](format func(T) (string, error), parse func(string) (T, error)) Codec[T] {
	return textCodec[T]{format: format, parse: parse}
}

type textCodec[T any] struct {
	format func(T) (string, error)
	parse  func(string) (T, error)
}

func (c textCodec[T]) configurationError() error {
	if c.format == nil || c.parse == nil {
		return ErrInvalidCodec
	}
	return nil
}

func (c textCodec[T]) Encode(v T) ([]byte, error) {
	if err := c.configurationError(); err != nil {
		return nil, err
	}
	s, err := c.format(v)
	if err != nil || !utf8.ValidString(s) {
		return nil, ErrInvalidValue
	}
	return json.Marshal(s)
}

func (c textCodec[T]) Decode(data []byte) (T, error) {
	var zero T
	if err := c.configurationError(); err != nil {
		return zero, err
	}
	if !ValidJSON(data) {
		return zero, ErrInvalidValue
	}
	b := bytes.TrimSpace(data)
	if len(b) == 0 || b[0] != '"' {
		return zero, ErrInvalidValue
	}
	var s string
	if json.Unmarshal(b, &s) != nil {
		return zero, ErrInvalidValue
	}
	v, err := c.parse(s)
	if err != nil {
		return zero, ErrInvalidValue
	}
	return v, nil
}
