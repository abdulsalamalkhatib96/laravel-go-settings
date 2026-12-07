package settings

import (
	"bytes"
	"encoding/json"
	"reflect"
	"regexp"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/codec"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/internal/typedjson"
)

var validName = regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$")

type field struct {
	index               int
	name                string
	required, encrypted bool
	codec               codec.Adapter
}

// UnknownFieldsPolicy controls setting names that are not in the definition.
// It applies to top-level settings; WithStrictJSON controls nested JSON objects.
type UnknownFieldsPolicy uint8

const (
	// PreserveUnknownFields allows rolling schema upgrades. Save retains unknown
	// top-level values, but never returns them in the typed value or Export.
	PreserveUnknownFields UnknownFieldsPolicy = iota
	RejectUnknownFields
)

type definitionOptions struct {
	codecs  *codec.Registry
	unknown UnknownFieldsPolicy
	strict  bool
	err     error
}

// DefinitionOption is applied before defaults are serialized.
type DefinitionOption func(*definitionOptions)

// WithCodecs snapshots the registry when Define is called. Codecs apply to the
// exact Go type of a whole setting. Nested types use native JSON interfaces.
func WithCodecs(registry *codec.Registry) DefinitionOption {
	return func(o *definitionOptions) {
		if registry == nil {
			o.err = ErrInvalidType
			return
		}
		o.codecs = registry.Clone()
	}
}

func WithUnknownFields(policy UnknownFieldsPolicy) DefinitionOption {
	return func(o *definitionOptions) {
		if policy != PreserveUnknownFields && policy != RejectUnknownFields {
			o.err = ErrInvalidType
		}
		o.unknown = policy
	}
}

// WithStrictJSON rejects unknown nested JSON members and case-insensitive field
// aliases. Duplicate members, invalid UTF-8, scalar nulls and type mismatches
// are rejected even without this option. Custom codecs/JSON methods own their
// internal schema validation.
func WithStrictJSON() DefinitionOption {
	return func(o *definitionOptions) { o.strict = true }
}

type validationRule[T any] struct {
	field, code string
	valid       func(T) bool
}

// Definition is immutable after construction. Builder methods return a new
// definition; register and use that returned pointer. Codecs and validators
// must be deterministic, side-effect-free and safe for concurrent calls.
type Definition[T any] struct {
	group    string
	fields   []field
	names    map[string]bool
	defaults map[string]json.RawMessage
	validate func(T) error
	rules    []validationRule[T]
	unknown  UnknownFieldsPolicy
	strict   bool
	err      error
}

func (d *Definition[T]) Group() string { return d.group }

// Define snapshots defaults immediately. Register reports invalid definitions
// and validates the decoded defaults before making the definition available.
func Define[T any](group string, defaults T, opts ...DefinitionOption) *Definition[T] {
	d := &Definition[T]{group: group, names: make(map[string]bool)}
	o := definitionOptions{}
	for _, opt := range opts {
		if opt == nil {
			d.err = ErrInvalidType
			return d
		}
		opt(&o)
	}
	if o.err != nil {
		d.err = o.err
		return d
	}
	d.unknown, d.strict = o.unknown, o.strict
	t := reflect.TypeOf((*T)(nil)).Elem()
	if t.Kind() != reflect.Struct || !validName.MatchString(group) {
		d.err = ErrInvalidType
		return d
	}
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.PkgPath != "" {
			continue
		}
		name, ok := sf.Tag.Lookup("settings")
		if name == "-" {
			continue
		}
		if !ok || !validName.MatchString(name) || d.names[name] || sf.Anonymous {
			d.err = fieldFailure("", "schema", ErrInvalidType)
			return d
		}
		for _, tag := range []string{"required", "encrypted"} {
			if value, exists := sf.Tag.Lookup(tag); exists && value != "true" && value != "false" {
				d.err = fieldFailure(name, "tag", ErrInvalidType)
				return d
			}
		}
		f := field{index: i, name: name, required: sf.Tag.Get("required") == "true", encrypted: sf.Tag.Get("encrypted") == "true"}
		if o.codecs != nil {
			f.codec, _ = o.codecs.Lookup(sf.Type)
		}
		if f.codec == nil {
			if err := typedjson.CheckType(sf.Type); err != nil {
				d.err = fieldFailure(name, "unsupported_type", ErrInvalidType)
				return d
			}
		}
		d.names[name] = true
		d.fields = append(d.fields, f)
	}
	if len(d.fields) == 0 {
		d.err = ErrInvalidType
		return d
	}
	d.defaults, d.err = d.encode(defaults)
	return d
}

// WithValidator adds an application validator alongside Validate and WithRule.
// Arbitrary error text is discarded to avoid exposing secret setting values.
func (d *Definition[T]) WithValidator(fn func(T) error) *Definition[T] {
	copy := *d
	copy.validate = fn
	return &copy
}

// WithRule adds a named predicate. field must be a known setting name, or empty
// for a group-level constraint. code is a static identifier such as "range".
// Failed rules are collected in a ValidationError without retaining values.
func (d *Definition[T]) WithRule(field, code string, fn func(T) bool) *Definition[T] {
	copy := *d
	if (field != "" && !d.names[field]) || !validName.MatchString(code) || fn == nil {
		copy.err = fieldFailure("", "rule", ErrInvalidType)
		return &copy
	}
	copy.rules = append(append([]validationRule[T](nil), d.rules...), validationRule[T]{field: field, code: code, valid: fn})
	return &copy
}

func nullable(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface:
		return true
	default:
		return false
	}
}

func requiredMissing(data []byte) bool {
	b := bytes.TrimSpace(data)
	return bytes.Equal(b, []byte("null")) || bytes.Equal(b, []byte(`""`))
}

// Required applies to the logical value as well as its wire representation. A
// custom codec must not turn an empty value into a nonempty marker to bypass it.
func requiredValueMissing(v reflect.Value) bool {
	type pointer struct {
		typ reflect.Type
		ptr uintptr
	}
	var seen map[pointer]bool
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return true
		}
		if v.Kind() == reflect.Pointer {
			p := pointer{v.Type(), v.Pointer()}
			if seen[p] {
				return false
			}
			if seen == nil {
				seen = make(map[pointer]bool)
			}
			seen[p] = true
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.String:
		return v.Len() == 0
	case reflect.Map, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

func (d *Definition[T]) encode(value T) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(d.fields))
	r := reflect.ValueOf(&value).Elem()
	for _, f := range d.fields {
		v := r.Field(f.index)
		if f.required && requiredValueMissing(v) {
			return nil, fieldFailure(f.name, "required", ErrMissingSetting)
		}
		var data []byte
		var err error
		if f.codec != nil {
			data, err = f.codec.Encode(v.Interface())
		} else {
			data, err = typedjson.Marshal(v)
		}
		if err != nil || !codec.ValidJSON(data) {
			return nil, fieldFailure(f.name, "encode", ErrInvalidValue)
		}
		if f.required && requiredMissing(data) {
			return nil, fieldFailure(f.name, "required", ErrMissingSetting)
		}
		if bytes.Equal(bytes.TrimSpace(data), []byte("null")) && !nullable(v.Type()) {
			return nil, fieldFailure(f.name, "null", ErrInvalidType)
		}
		out[f.name] = append(json.RawMessage(nil), data...)
	}
	return out, nil
}

func (d *Definition[T]) decode(values map[string]json.RawMessage) (T, error) {
	var out T
	fail := func(err error) (T, error) { var zero T; return zero, err }
	if d.unknown == RejectUnknownFields {
		for name := range values {
			if !d.names[name] {
				// Unknown names come from storage and can themselves contain secrets.
				return fail(fieldFailure("", "unknown_field", ErrInvalidType))
			}
		}
	}
	r := reflect.ValueOf(&out).Elem()
	for _, f := range d.fields {
		data, exists := values[f.name]
		if !exists {
			data, exists = d.defaults[f.name]
		}
		if !exists {
			return fail(fieldFailure(f.name, "missing", ErrMissingSetting))
		}
		if !codec.ValidJSON(data) {
			return fail(fieldFailure(f.name, "json", ErrInvalidType))
		}
		if f.required && requiredMissing(data) {
			return fail(fieldFailure(f.name, "required", ErrMissingSetting))
		}
		target := r.Field(f.index)
		if bytes.Equal(bytes.TrimSpace(data), []byte("null")) && !nullable(target.Type()) {
			return fail(fieldFailure(f.name, "null", ErrInvalidType))
		}
		if f.codec != nil {
			decoded, err := f.codec.Decode(data)
			v := reflect.ValueOf(decoded)
			if err != nil {
				return fail(fieldFailure(f.name, "decode", ErrInvalidType))
			}
			if !v.IsValid() {
				if target.Kind() != reflect.Interface {
					return fail(fieldFailure(f.name, "decode", ErrInvalidType))
				}
				target.SetZero()
			} else if v.Type().AssignableTo(target.Type()) {
				target.Set(v)
			} else {
				return fail(fieldFailure(f.name, "decode", ErrInvalidType))
			}
		} else if err := typedjson.Unmarshal(data, target, d.strict); err != nil {
			return fail(fieldFailure(f.name, "decode", ErrInvalidType))
		}
		if f.required && requiredValueMissing(target) {
			return fail(fieldFailure(f.name, "required", ErrMissingSetting))
		}
	}
	return out, nil
}

// prepare validates a separate decoded copy, keeping even an accidentally
// mutating validator away from the value returned to the caller. No validator
// or decoder is invoked after a successful repository write.
func (d *Definition[T]) prepare(values map[string]json.RawMessage) (T, error) {
	v, err := d.decode(values)
	if err != nil {
		return v, err
	}
	if d.hasValidation() {
		validationValue, err := d.decode(values)
		if err != nil {
			var zero T
			return zero, err
		}
		if err := d.check(validationValue); err != nil {
			var zero T
			return zero, err
		}
	}
	return v, nil
}
