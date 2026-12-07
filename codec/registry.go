package codec

import (
	"bytes"
	"reflect"
	"sync"
)

// Registry binds an exact Go type to one codec. Its zero value is usable.
// Registration and lookup are safe concurrently. Do not copy a Registry value;
// use Clone to take an independent snapshot of its bindings.
type Registry struct {
	mu     sync.RWMutex
	codecs map[reflect.Type]Adapter
}

func NewRegistry() *Registry {
	return &Registry{codecs: make(map[reflect.Type]Adapter)}
}

// Register adds a codec once for T. A nil registry, a nil codec (including a
// typed nil), and invalid built-in codec configurations are rejected.
func Register[T any](r *Registry, c Codec[T]) error {
	if r == nil || isNil(c) {
		return ErrInvalidCodec
	}
	if v, ok := c.(interface{ configurationError() error }); ok && v.configurationError() != nil {
		return ErrInvalidCodec
	}
	t := reflect.TypeFor[T]()
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.codecs[t]; exists {
		return ErrDuplicateCodec
	}
	if r.codecs == nil {
		r.codecs = make(map[reflect.Type]Adapter)
	}
	r.codecs[t] = typedAdapter[T]{codec: c}
	return nil
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return r.IsNil()
	default:
		return false
	}
}

// Clone freezes the set of type bindings at the time of this call. Codec
// implementations themselves are shared, so their configuration must be
// immutable and their methods safe for concurrent use. A nil receiver returns
// nil, rather than silently accepting an invalid configuration.
func (r *Registry) Clone() *Registry {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := NewRegistry()
	for typ, c := range r.codecs {
		out.codecs[typ] = c
	}
	return out
}

// Lookup returns the codec bound to exactly t. A nil receiver or type has no
// matching codec. Pointer and value types are independent registrations.
func (r *Registry) Lookup(t reflect.Type) (Adapter, bool) {
	if r == nil || t == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.codecs[t]
	return c, ok
}

type typedAdapter[T any] struct {
	codec Codec[T]
}

func (a typedAdapter[T]) Encode(value any) ([]byte, error) {
	v, ok := value.(T)
	if !ok {
		// A nil interface value has no dynamic type but is a valid value of
		// a registered interface type. Concrete pointer nils use the branch above.
		if value != nil || reflect.TypeFor[T]().Kind() != reflect.Interface {
			return nil, ErrTypeMismatch
		}
	}
	b, err := a.codec.Encode(v)
	if err != nil || !ValidJSON(b) {
		return nil, ErrInvalidValue
	}
	return bytes.Clone(b), nil
}

func (a typedAdapter[T]) Decode(data []byte) (any, error) {
	if !ValidJSON(data) {
		return nil, ErrInvalidValue
	}
	v, err := a.codec.Decode(bytes.Clone(data))
	if err != nil {
		return nil, ErrInvalidValue
	}
	return v, nil
}
