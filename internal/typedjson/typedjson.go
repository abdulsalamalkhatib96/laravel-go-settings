// Package typedjson keeps settings' JSON boundary type-safe while delegating
// encoding and conversion to encoding/json. Custom JSON and text types own
// validation of their internal representation.
package typedjson

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/codec"
)

// ErrType never contains input data or errors returned by user code.
var ErrType = errors.New("settings: invalid JSON type")

var (
	jsonMarshaler   = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	jsonUnmarshaler = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()
	textMarshaler   = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
	textUnmarshaler = reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
)

func implements(t, iface reflect.Type) bool {
	return t.Implements(iface) || reflect.PointerTo(t).Implements(iface)
}

func customPair(t reflect.Type) bool {
	return implements(t, jsonMarshaler) && implements(t, jsonUnmarshaler) ||
		implements(t, textMarshaler) && implements(t, textUnmarshaler)
}

// CheckType rejects unsupported fields even when their current value is nil.
// A matching pair of native JSON or text interfaces provides an explicit escape
// hatch for a custom representation. Custom registry codecs are resolved by the
// caller before this function is used.
func CheckType(t reflect.Type) error {
	if t == nil {
		return ErrType
	}
	return checkType(t, make(map[reflect.Type]bool))
}

func checkType(t reflect.Type, seen map[reflect.Type]bool) error {
	if t.Kind() == reflect.Interface {
		return ErrType
	}
	if seen[t] {
		return nil
	}
	seen[t] = true
	if customPair(t) {
		return nil
	}
	switch t.Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return nil
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return checkType(t.Elem(), seen)
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return ErrType
		}
		return checkType(t.Elem(), seen)
	case reflect.Struct:
		fields, err := structFields(t)
		if err != nil || len(fields) == 0 {
			return ErrType
		}
		for _, f := range fields {
			if err := checkType(f.typ, seen); err != nil {
				return err
			}
		}
		return nil
	default:
		return ErrType
	}
}

// Marshal uses an addressable value so pointer-receiver JSON/text marshalers
// behave the same for a setting as they do when decoding that setting.
func Marshal(v reflect.Value) ([]byte, error) {
	if !v.IsValid() || !v.CanInterface() {
		return nil, ErrType
	}
	copy := reflect.New(v.Type())
	copy.Elem().Set(v)
	data, err := json.Marshal(copy.Interface())
	if err != nil || !codec.ValidJSON(data) {
		return nil, ErrType
	}
	return bytes.Clone(data), nil
}

// Unmarshal rejects ambiguous JSON and nulls for non-nullable values throughout
// native containers. Arrays must have exactly their declared length. When strict
// is true, native struct keys must match their JSON names exactly and unknown
// keys fail. User-defined JSON/text decoders own the schema inside their value.
// The target is changed only after the complete value has decoded successfully.
func Unmarshal(data []byte, target reflect.Value, strict bool) error {
	if !target.IsValid() || !target.CanSet() || !codec.ValidJSON(data) {
		return ErrType
	}
	if err := checkValue(data, target.Type(), strict); err != nil {
		return ErrType
	}
	temp := reflect.New(target.Type())
	if err := json.Unmarshal(data, temp.Interface()); err != nil {
		return ErrType
	}
	target.Set(temp.Elem())
	return nil
}

func nullable(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice:
		return true
	default:
		return false
	}
}

func checkValue(data []byte, t reflect.Type, strict bool) error {
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) {
		if nullable(t) {
			return nil
		}
		return ErrType
	}
	if implements(t, jsonUnmarshaler) || implements(t, textUnmarshaler) {
		return nil
	}
	switch t.Kind() {
	case reflect.Pointer:
		return checkValue(data, t.Elem(), strict)
	case reflect.Struct:
		fields, err := structFields(t)
		if err != nil {
			return ErrType
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(data, &object); err != nil {
			return ErrType
		}
		for name, value := range object {
			field, found := findField(fields, name, strict)
			if !found {
				if strict {
					return ErrType
				}
				continue
			}
			quotedValue := bytes.TrimSpace(value)
			if field.quoted && len(quotedValue) > 0 && quotedValue[0] == '"' {
				var inner string
				if err := json.Unmarshal(value, &inner); err != nil {
					return ErrType
				}
				// The standard library's treatment of ,string on named pointer
				// types differs across supported Go releases. Preflight a valid
				// inner JSON value (especially null), but let the final native
				// decode decide which representation this field accepts. Custom
				// JSON decoders can also accept non-JSON string contents.
				if codec.ValidJSON([]byte(inner)) {
					value = json.RawMessage(inner)
				}
			}
			if err := checkValue(value, field.typ, strict); err != nil {
				return err
			}
		}
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return ErrType
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(data, &object); err != nil {
			return ErrType
		}
		for _, value := range object {
			if err := checkValue(value, t.Elem(), strict); err != nil {
				return err
			}
		}
	case reflect.Array, reflect.Slice:
		// encoding/json additionally accepts a base64 string for byte slices.
		if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 && len(data) > 0 && data[0] == '"' {
			return nil
		}
		var array []json.RawMessage
		if err := json.Unmarshal(data, &array); err != nil || t.Kind() == reflect.Array && len(array) != t.Len() {
			return ErrType
		}
		for _, value := range array {
			if err := checkValue(value, t.Elem(), strict); err != nil {
				return err
			}
		}
	}
	return nil
}

type jsonField struct {
	name   string
	typ    reflect.Type
	index  []int
	tagged bool
	quoted bool
}

type fieldSet struct {
	fields []jsonField
	err    error
}

// Types, unlike settings values, are immutable. Cache only schema metadata so
// decoding a large slice of the same struct does not repeat reflection work.
var fieldCache sync.Map // map[reflect.Type]fieldSet

func findField(fields []jsonField, name string, strict bool) (jsonField, bool) {
	for _, f := range fields {
		if f.name == name {
			return f, true
		}
	}
	if !strict {
		for _, f := range fields {
			if strings.EqualFold(f.name, name) {
				return f, true
			}
		}
	}
	return jsonField{}, false
}

// structFields follows encoding/json's promotion and tagged-field precedence.
// Ambiguous fields are rejected instead of silently disappearing from storage.
func structFields(t reflect.Type) ([]jsonField, error) {
	if value, ok := fieldCache.Load(t); ok {
		cached := value.(fieldSet)
		return cached.fields, cached.err
	}
	fields, err := collectFields(t)
	value, _ := fieldCache.LoadOrStore(t, fieldSet{fields, err})
	cached := value.(fieldSet)
	return cached.fields, cached.err
}

func collectFields(t reflect.Type) ([]jsonField, error) {
	var candidates []jsonField
	var visit func(reflect.Type, []int, map[reflect.Type]bool)
	visit = func(current reflect.Type, prefix []int, ancestors map[reflect.Type]bool) {
		if ancestors[current] {
			return
		}
		ancestors[current] = true
		defer delete(ancestors, current)
		for i := 0; i < current.NumField(); i++ {
			f := current.Field(i)
			base := f.Type
			if base.Kind() == reflect.Pointer {
				base = base.Elem()
			}
			if f.PkgPath != "" && (!f.Anonymous || base.Kind() != reflect.Struct) {
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			parts := strings.Split(tag, ",")
			name := parts[0]
			if !validTag(name) {
				name = ""
			}
			index := append(append([]int(nil), prefix...), i)
			if name == "" && f.Anonymous && base.Kind() == reflect.Struct {
				visit(base, index, ancestors)
				continue
			}
			tagged := name != ""
			if name == "" {
				name = f.Name
			}
			quoted := false
			for _, option := range parts[1:] {
				if option == "string" {
					switch base.Kind() {
					case reflect.Bool, reflect.String,
						reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
						reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
						reflect.Float32, reflect.Float64:
						quoted = true
					}
				}
			}
			candidates = append(candidates, jsonField{name, f.Type, index, tagged, quoted})
		}
	}
	visit(t, nil, make(map[reflect.Type]bool))
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.name != b.name {
			return a.name < b.name
		}
		if len(a.index) != len(b.index) {
			return len(a.index) < len(b.index)
		}
		if a.tagged != b.tagged {
			return a.tagged
		}
		return lessIndex(a.index, b.index)
	})
	fields := make([]jsonField, 0, len(candidates))
	for i := 0; i < len(candidates); {
		j := i + 1
		for j < len(candidates) && candidates[j].name == candidates[i].name {
			j++
		}
		if j-i > 1 && len(candidates[i].index) == len(candidates[i+1].index) && candidates[i].tagged == candidates[i+1].tagged {
			return nil, ErrType
		}
		fields = append(fields, candidates[i])
		i = j
	}
	sort.Slice(fields, func(i, j int) bool { return lessIndex(fields[i].index, fields[j].index) })
	return fields, nil
}

func lessIndex(a, b []int) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// encoding/json accepts punctuation and Unicode letters/digits in tag names,
// but excludes quotes and backslashes.
func validTag(name string) bool {
	if name == "" {
		return false
	}
	for _, c := range name {
		switch {
		case strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", c):
		case unicode.IsLetter(c), unicode.IsDigit(c):
		default:
			return false
		}
	}
	return true
}
