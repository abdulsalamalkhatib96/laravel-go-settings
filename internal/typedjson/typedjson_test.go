package typedjson_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/internal/typedjson"
)

type recursive struct {
	Count int        `json:"count"`
	Next  *recursive `json:"next,omitempty"`
}

type pointerJSON struct{ value string }

func (v *pointerJSON) MarshalJSON() ([]byte, error) { return json.Marshal(v.value) }
func (v *pointerJSON) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &v.value)
}

type textValue struct{ value string }

func (v *textValue) MarshalText() ([]byte, error) { return []byte(v.value), nil }
func (v *textValue) UnmarshalText(data []byte) error {
	v.value = string(data)
	return nil
}

type left struct{ Field int }
type right struct{ Field int }
type ambiguous struct {
	left
	right
}
type tagged struct {
	Field int `json:"Field"`
}
type dominated struct {
	left
	tagged
}

func TestCheckType(t *testing.T) {
	for _, value := range []any{
		"", false, int(0), uint64(0), float64(0), []string(nil),
		map[string]*recursive(nil), recursive{}, time.Time{}, pointerJSON{},
		textValue{}, json.RawMessage(nil), dominated{},
		struct {
			Visible int
			Ignored func() `json:"-"`
			hidden  chan int
		}{},
	} {
		t.Run(reflect.TypeOf(value).String(), func(t *testing.T) {
			if err := typedjson.CheckType(reflect.TypeOf(value)); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, typ := range []reflect.Type{
		nil,
		reflect.TypeOf((*any)(nil)).Elem(),
		reflect.TypeOf((*interface {
			json.Marshaler
			json.Unmarshaler
		})(nil)).Elem(),
		reflect.TypeOf(map[int]string(nil)),
		reflect.TypeOf((chan int)(nil)),
		reflect.TypeOf((func())(nil)),
		reflect.TypeOf(complex(1, 0)),
		reflect.TypeOf(uintptr(0)),
		reflect.TypeOf(struct{ Nested []map[string]chan int }{}),
		reflect.TypeOf(struct{}{}),
		reflect.TypeOf(time.Location{}),
		reflect.TypeOf(ambiguous{}),
	} {
		if err := typedjson.CheckType(typ); !errors.Is(err, typedjson.ErrType) {
			t.Fatalf("type %v: expected error, got %v", typ, err)
		}
	}
}

func decode[T any](data string, strict bool) (T, error) {
	var out T
	err := typedjson.Unmarshal([]byte(data), reflect.ValueOf(&out).Elem(), strict)
	return out, err
}

func TestPointerReceiverJSONAndTextRoundTrip(t *testing.T) {
	type config struct {
		JSON pointerJSON `json:"json"`
		Text textValue   `json:"text"`
	}
	value := config{pointerJSON{"hello"}, textValue{"world"}}
	data, err := typedjson.Marshal(reflect.ValueOf(value))
	if err != nil || string(data) != `{"json":"hello","text":"world"}` {
		t.Fatalf("%s: %v", data, err)
	}
	got, err := decode[config](string(data), true)
	if err != nil || !reflect.DeepEqual(got, value) {
		t.Fatalf("round trip: %#v %v", got, err)
	}
	data, err = typedjson.Marshal(reflect.ValueOf(value.JSON))
	if err != nil || string(data) != `"hello"` {
		t.Fatalf("pointer-only field marshal: %s %v", data, err)
	}
}

func TestNestedNullAndArrays(t *testing.T) {
	type inner struct {
		Count int `json:"count"`
	}
	type config struct {
		Nested inner            `json:"nested"`
		Items  []int            `json:"items"`
		Map    map[string]inner `json:"map"`
		Fixed  [2]int           `json:"fixed"`
		Maybe  *int             `json:"maybe"`
	}
	for _, input := range []string{
		`null`, `{"nested":null}`, `{"nested":{"count":null}}`,
		`{"items":[1,null]}`, `{"map":{"key":{"count":null}}}`,
		`{"fixed":null}`, `{"fixed":[1]}`, `{"fixed":[1,2,3]}`,
		`{"fixed":[1,null]}`,
	} {
		t.Run(input, func(t *testing.T) {
			if _, err := decode[config](input, false); !errors.Is(err, typedjson.ErrType) {
				t.Fatalf("accepted invalid value: %v", err)
			}
		})
	}
	for _, input := range []string{
		`{}`, `{"items":null,"map":null,"maybe":null}`,
		`{"nested":{"count":0},"items":[],"map":{},"fixed":[1,2]}`,
	} {
		if _, err := decode[config](input, true); err != nil {
			t.Fatalf("valid %s: %v", input, err)
		}
	}
	if _, err := decode[time.Time](`null`, false); err == nil {
		t.Fatal("non-nullable custom JSON type accepted null")
	}
	if got, err := decode[*time.Time](`null`, true); err != nil || got != nil {
		t.Fatal("nullable custom JSON type rejected null", err)
	}
}

func TestUnknownAndCasePolicy(t *testing.T) {
	type config struct {
		Count int `json:"count"`
	}
	for _, input := range []string{`{"COUNT":2}`, `{"unknown":2}`} {
		if _, err := decode[config](input, false); err != nil {
			t.Fatalf("compatible decoding %s: %v", input, err)
		}
		if _, err := decode[config](input, true); err == nil {
			t.Fatalf("strict decoding accepted %s", input)
		}
	}
	if got, err := decode[config](`{"count":2}`, true); err != nil || got.Count != 2 {
		t.Fatal(got, err)
	}
}

func TestStringTagsAndEmbedding(t *testing.T) {
	type quoted struct {
		Count int     `json:"count,string"`
		Name  string  `json:"name,string,omitempty"`
		Maybe *int    `json:"maybe,string"`
		Rate  float64 `json:"rate,string"`
	}
	value := quoted{Count: 12, Name: "alpha", Rate: 1.5}
	data, err := typedjson.Marshal(reflect.ValueOf(value))
	if err != nil {
		t.Fatal(err)
	}
	got, err := decode[quoted](string(data), true)
	if err != nil || !reflect.DeepEqual(got, value) {
		t.Fatalf("quoted roundtrip: %s %#v %v", data, got, err)
	}
	for _, input := range []string{`{"count":"null"}`, `{"count":null}`, `{"name":"null"}`, `{"count":12}`} {
		if _, err := decode[quoted](input, true); err == nil {
			t.Fatalf("accepted quoted invalid input %s", input)
		}
	}
	if got, err := decode[dominated](`{"Field":7}`, true); err != nil || got.tagged.Field != 7 || got.left.Field != 0 {
		t.Fatalf("embedded tagged field precedence: %#v %v", got, err)
	}
	type embedded struct {
		recursive
		Visible bool `json:"visible"`
	}
	if got, err := decode[embedded](`{"count":4,"next":{"count":5},"visible":false}`, true); err != nil || got.Count != 4 || got.Next.Count != 5 {
		t.Fatalf("embedded recursive fields: %#v %v", got, err)
	}
}

func TestStringTagsMatchNativeForNamedPointers(t *testing.T) {
	// Go releases differ on whether ,string applies to a named pointer. Both
	// serialization and accepted wire values must follow the native runtime,
	// without hardcoding a version or weakening null checks on native scalars.
	type intPointer *int
	type boolPointer *bool
	type stringPointer *string
	n, b, s := 42, true, "hello"
	for _, value := range []any{
		struct {
			Value intPointer `json:"value,string"`
		}{intPointer(&n)},
		struct {
			Value boolPointer `json:"value,string"`
		}{boolPointer(&b)},
		struct {
			Value stringPointer `json:"value,string"`
		}{stringPointer(&s)},
	} {
		typ := reflect.TypeOf(value)
		nativeData, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		data, err := typedjson.Marshal(reflect.ValueOf(value))
		if err != nil || !bytes.Equal(data, nativeData) {
			t.Fatalf("%v marshal: %s, native %s, error %v", typ, data, nativeData, err)
		}
		result := reflect.New(typ)
		if err := typedjson.Unmarshal(data, result.Elem(), true); err != nil || !reflect.DeepEqual(result.Elem().Interface(), value) {
			t.Fatalf("%v roundtrip: %s %v", typ, data, err)
		}
		for _, input := range []string{
			`{"value":42}`, `{"value":"42"}`, `{"value":true}`, `{"value":"true"}`,
			`{"value":"hello"}`, `{"value":"\"hello\""}`, `{"value":"null"}`, `{"value":null}`,
		} {
			native, actual := reflect.New(typ), reflect.New(typ)
			nativeErr := json.Unmarshal([]byte(input), native.Interface())
			err := typedjson.Unmarshal([]byte(input), actual.Elem(), true)
			if (err == nil) != (nativeErr == nil) || err == nil && !reflect.DeepEqual(native.Elem().Interface(), actual.Elem().Interface()) {
				t.Fatalf("%v input %s: native error %v, typed error %v", typ, input, nativeErr, err)
			}
		}
	}
}

type quotedJSON string

func (v quotedJSON) MarshalJSON() ([]byte, error) { return json.Marshal(string(v)) }
func (v *quotedJSON) UnmarshalJSON(data []byte) error {
	// A custom JSON decoder can support either a regular JSON string or the
	// unquoted content supplied by encoding/json for a ,string field.
	if len(data) != 0 && data[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		*v = quotedJSON(text)
		return nil
	}
	*v = quotedJSON(data)
	return nil
}

func TestStringTagsHonorCustomJSONDecoders(t *testing.T) {
	type config struct {
		Value quotedJSON `json:"value,string"`
	}
	value := config{Value: "plain-token"}
	data, err := typedjson.Marshal(reflect.ValueOf(value))
	if err != nil {
		t.Fatal(err)
	}
	var native config
	if err := json.Unmarshal(data, &native); err != nil || native != value {
		t.Fatal("native custom roundtrip", native, err)
	}
	got, err := decode[config](string(data), true)
	if err != nil || got != value {
		t.Fatal("custom decoder did not receive its native representation", got, err)
	}
	for _, input := range []string{`{"value":null}`, `{"value":"null"}`} {
		if _, err := decode[config](input, true); err == nil {
			t.Fatalf("non-nullable custom field accepted null: %s", input)
		}
	}
}

func TestStrictJSONAndAtomicDecode(t *testing.T) {
	type config struct {
		Count uint8  `json:"count"`
		Name  string `json:"name"`
	}
	for _, input := range [][]byte{
		[]byte(`{"count":1,"count":2}`),
		[]byte(`{"count":1} {}`),
		[]byte(`{"name":"changed","count":256}`),
		[]byte(`{"count":-1}`),
		[]byte(`{"count":1.5}`),
		[]byte(`{"count":"2"}`),
		{'{', '"', 'n', 'a', 'm', 'e', '"', ':', '"', 0xff, '"', '}'},
	} {
		value := config{Count: 8, Name: "original"}
		if err := typedjson.Unmarshal(input, reflect.ValueOf(&value).Elem(), false); err == nil {
			t.Fatalf("accepted %q", input)
		}
		if value.Count != 8 || value.Name != "original" {
			t.Fatal("failed decoding mutated target")
		}
	}
	if err := typedjson.Unmarshal([]byte(`1`), reflect.ValueOf(1), false); err == nil {
		t.Fatal("accepted unsettable target")
	}
	if _, err := typedjson.Marshal(reflect.Value{}); err == nil {
		t.Fatal("accepted invalid reflect value")
	}
	if _, err := typedjson.Marshal(reflect.ValueOf(math.Inf(1))); err == nil {
		t.Fatal("accepted infinity")
	}
}

func TestBytesAndLargeIntegers(t *testing.T) {
	for _, input := range []string{`"aGVsbG8="`, `[104,101,108,108,111]`} {
		got, err := decode[[]byte](input, true)
		if err != nil || !bytes.Equal(got, []byte("hello")) {
			t.Fatal(input, got, err)
		}
	}
	if _, err := decode[[]byte](`[null]`, true); err == nil {
		t.Fatal("accepted null byte")
	}
	got, err := decode[uint64](`18446744073709551615`, true)
	if err != nil || got != math.MaxUint64 {
		t.Fatal("lost uint64 precision", got, err)
	}
}

type privateError struct{ Value int }

func (*privateError) MarshalJSON() ([]byte, error) { return nil, errors.New("private-token") }
func (*privateError) UnmarshalJSON([]byte) error   { return errors.New("private-token") }

func TestCustomErrorsAreSanitized(t *testing.T) {
	if _, err := typedjson.Marshal(reflect.ValueOf(privateError{})); err == nil || strings.Contains(err.Error(), "private-token") || errors.Unwrap(err) != nil {
		t.Fatal("unsafe marshal error", err)
	}
	if _, err := decode[privateError](`{}`, false); err == nil || strings.Contains(err.Error(), "private-token") || errors.Unwrap(err) != nil {
		t.Fatal("unsafe decode error", err)
	}
}
