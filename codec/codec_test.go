package codec_test

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/codec"
)

type wireCodec[T any] struct {
	encode func(T) ([]byte, error)
	decode func([]byte) (T, error)
}

func (c *wireCodec[T]) Encode(v T) ([]byte, error) { return c.encode(v) }
func (c *wireCodec[T]) Decode(b []byte) (T, error) { return c.decode(b) }

func TestRegistryBindingsAndSnapshot(t *testing.T) {
	r := codec.NewRegistry()
	if err := codec.Register[time.Duration](r, codec.Duration{}); err != nil {
		t.Fatal(err)
	}
	if err := codec.Register[time.Duration](r, codec.Duration{}); !errors.Is(err, codec.ErrDuplicateCodec) {
		t.Fatalf("duplicate: %v", err)
	}
	snapshot := r.Clone()
	if err := codec.Register[*time.Location](r, codec.Location{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := snapshot.Lookup(reflect.TypeFor[*time.Location]()); ok {
		t.Fatal("snapshot followed a later registration")
	}
	if _, ok := snapshot.Lookup(reflect.TypeFor[int64]()); ok {
		t.Fatal("registry matched an underlying type")
	}
	if _, ok := snapshot.Lookup(reflect.TypeFor[*time.Duration]()); ok {
		t.Fatal("registry matched a pointer implicitly")
	}
	a, ok := snapshot.Lookup(reflect.TypeFor[time.Duration]())
	if !ok {
		t.Fatal("missing duration")
	}
	if _, err := a.Encode(int64(12)); !errors.Is(err, codec.ErrTypeMismatch) {
		t.Fatalf("implicit conversion: %v", err)
	}
	b, err := a.Encode(90 * time.Second)
	if err != nil || string(b) != `"1m30s"` {
		t.Fatalf("encode: %q %v", b, err)
	}
	v, err := a.Decode(b)
	if err != nil || v != 90*time.Second {
		t.Fatalf("decode: %v %v", v, err)
	}
}

func TestRegistryInvalidConfiguration(t *testing.T) {
	var nilCodec *wireCodec[int]
	for _, r := range []*codec.Registry{nil, codec.NewRegistry()} {
		if err := codec.Register[int](r, nilCodec); !errors.Is(err, codec.ErrInvalidCodec) {
			t.Fatal(err)
		}
	}
	if err := codec.Register[time.Duration](nil, codec.Duration{}); !errors.Is(err, codec.ErrInvalidCodec) {
		t.Fatal(err)
	}
	var zero codec.Registry
	if err := codec.Register[time.Duration](&zero, codec.Duration{}); err != nil {
		t.Fatal(err)
	}
	if err := codec.Register[string](&zero, codec.Text[string](nil, nil)); !errors.Is(err, codec.ErrInvalidCodec) {
		t.Fatal(err)
	}
	if err := codec.Register[int](&zero, codec.Enum[int]()); !errors.Is(err, codec.ErrInvalidCodec) {
		t.Fatal(err)
	}
	var absent *codec.Registry
	if absent.Clone() != nil {
		t.Fatal("nil clone accepted")
	}
	if _, ok := absent.Lookup(reflect.TypeFor[int]()); ok {
		t.Fatal("nil lookup")
	}
}

func TestRegistryConcurrentRegistrationAndCloning(t *testing.T) {
	r := codec.NewRegistry()
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := codec.Register[time.Duration](r, codec.Duration{})
			if err != nil && !errors.Is(err, codec.ErrDuplicateCodec) {
				t.Error(err)
			}
			clone := r.Clone()
			adapter, ok := clone.Lookup(reflect.TypeFor[time.Duration]())
			if !ok {
				t.Error("missing completed registration")
				return
			}
			if _, err := adapter.Encode(time.Second); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestAdapterCopiesBuffersAndSanitizesErrors(t *testing.T) {
	r := codec.NewRegistry()
	encoded := []byte(`"safe"`)
	pluginErr := errors.New("secret-password-in-plugin-error")
	c := &wireCodec[string]{
		encode: func(s string) ([]byte, error) {
			if s == "fail" {
				return nil, pluginErr
			}
			return encoded, nil
		},
		decode: func(b []byte) (string, error) {
			b[1] = 'x'
			if strings.Contains(string(b), "fail") {
				return "", pluginErr
			}
			return string(b), nil
		},
	}
	if err := codec.Register[string](r, c); err != nil {
		t.Fatal(err)
	}
	a, _ := r.Lookup(reflect.TypeFor[string]())
	b, err := a.Encode("ok")
	if err != nil {
		t.Fatal(err)
	}
	b[1] = 'z'
	if string(encoded) != `"safe"` {
		t.Fatal("output aliases codec buffer")
	}
	input := []byte(`"safe"`)
	if _, err := a.Decode(input); err != nil {
		t.Fatal(err)
	}
	if string(input) != `"safe"` {
		t.Fatal("decoder mutated caller bytes")
	}
	if _, err := a.Encode("fail"); err != codec.ErrInvalidValue || strings.Contains(err.Error(), "password") || errors.Is(err, pluginErr) {
		t.Fatalf("unsafe error: %v", err)
	}
	if _, err := a.Decode([]byte(`"xfail"`)); err != codec.ErrInvalidValue || strings.Contains(err.Error(), "password") {
		t.Fatalf("unsafe decode error: %v", err)
	}
	encoded = []byte(`{"same":1,"same":2}`)
	if _, err := a.Encode("ok"); err != codec.ErrInvalidValue {
		t.Fatalf("accepted ambiguous plugin bytes: %v", err)
	}
	if _, err := a.Decode([]byte(`{} {}`)); err != codec.ErrInvalidValue {
		t.Fatalf("accepted trailing plugin bytes: %v", err)
	}
}

func TestValidJSON(t *testing.T) {
	for _, s := range []string{
		`null`, `true`, `""`, `18446744073709551615`, `1e9000`,
		`{"a":[null,{"b":false}],"c":[]}`, ` [1,2] `,
		`"\uD83D\uDE00"`, `"\\ud800"`, `"\u0000"`, `"\uABCD"`,
		strings.Repeat("[", 256) + "0" + strings.Repeat("]", 256),
	} {
		if !codec.ValidJSON([]byte(s)) {
			t.Errorf("valid input rejected: %q", s)
		}
	}
	for _, s := range []string{
		``, `NaN`, `01`, `{} {}`, `[] true`, `{"a":1,"a":2}`,
		`{"a":1,"\u0061":2}`, `[{"nested":null,"nested":0}]`,
		`[1,]`, `{"x":}`, `{"a":1`, "\"\xff\"",
		`"\ud800"`, `"\udc00"`, `"\ud800\u0000"`, `"\ud800x"`,
		`"\u000g"`, `"\u123"`, `"\ud800\u123"`, `"unfinished\`,
		strings.Repeat("[", 257) + "0" + strings.Repeat("]", 257),
	} {
		if codec.ValidJSON([]byte(s)) {
			t.Errorf("invalid input accepted: %q", s)
		}
	}
}

func TestDurationBoundariesAndLegacyNumbers(t *testing.T) {
	c := codec.Duration{}
	for _, v := range []time.Duration{0, -time.Nanosecond, time.Nanosecond, 90 * time.Second, time.Duration(math.MinInt64), time.Duration(math.MaxInt64)} {
		b, err := c.Encode(v)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := c.Decode(b)
		if err != nil || decoded != v {
			t.Fatalf("round trip %v: %v %v", v, decoded, err)
		}
		decoded, err = c.Decode([]byte(strconv.FormatInt(int64(v), 10)))
		if err != nil || decoded != v {
			t.Fatalf("legacy %v: %v %v", v, decoded, err)
		}
	}
	for _, s := range []string{`null`, `true`, `"0"`, `"-0"`, `"300"`, `"bad-secret"`, `1.5`, `1e3`, `9223372036854775808`, `-9223372036854775809`, `"99999999999999999999h"`, `"1s" "2s"`} {
		if _, err := c.Decode([]byte(s)); err != codec.ErrInvalidValue {
			t.Errorf("accepted %s: %v", s, err)
		}
	}
}

func TestLocationNamesAndNull(t *testing.T) {
	c := codec.Location{}
	for _, name := range []string{"UTC", "Asia/Dubai", "America/New_York"} {
		v, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		b, err := c.Encode(v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := c.Decode(b)
		if err != nil || got.String() != name {
			t.Fatalf("%s: %v %v", name, got, err)
		}
		for _, month := range []time.Month{time.January, time.July} {
			instant := time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC)
			_, wantOffset := instant.In(v).Zone()
			_, gotOffset := instant.In(got).Zone()
			if gotOffset != wantOffset {
				t.Fatalf("zone offset changed for %s", name)
			}
		}
	}
	if b, err := c.Encode(nil); err != nil || string(b) != "null" {
		t.Fatalf("nil: %s %v", b, err)
	}
	if v, err := c.Decode([]byte(" null ")); err != nil || v != nil {
		t.Fatalf("null: %v %v", v, err)
	}
	for _, v := range []*time.Location{time.Local, time.FixedZone("secret-fixed-zone", 3600), time.FixedZone("UTC", 3600), time.FixedZone("", 3600)} {
		if _, err := c.Encode(v); err != codec.ErrInvalidValue {
			t.Errorf("unsupported zone accepted: %v", err)
		}
	}
	for _, s := range []string{`"Local"`, `""`, `"no-secret-zone"`, `"../UTC"`, `{}`, `0`, `true`} {
		if _, err := c.Decode([]byte(s)); err != codec.ErrInvalidValue {
			t.Errorf("accepted timezone input %s: %v", s, err)
		}
	}
}

func TestTextCodecExactNumbersAndErrors(t *testing.T) {
	c := codec.Text[uint64](func(v uint64) (string, error) { return strconv.FormatUint(v, 10), nil }, func(s string) (uint64, error) { return strconv.ParseUint(s, 10, 64) })
	b, err := c.Encode(math.MaxUint64)
	if err != nil || string(b) != `"18446744073709551615"` {
		t.Fatalf("lossy text encoding: %s %v", b, err)
	}
	v, err := c.Decode(b)
	if err != nil || v != math.MaxUint64 {
		t.Fatalf("lossy text decoding: %d %v", v, err)
	}
	for _, s := range []string{`null`, `123`, `{}`, `"password"`, `"18446744073709551616"`} {
		if _, err := c.Decode([]byte(s)); err != codec.ErrInvalidValue {
			t.Errorf("accepted text %s: %v", s, err)
		}
	}
	bad := codec.Text[string](func(s string) (string, error) { return "", errors.New("secret") }, func(s string) (string, error) { return "", errors.New(s) })
	if _, err := bad.Encode("password"); err != codec.ErrInvalidValue {
		t.Fatal(err)
	}
	if _, err := bad.Decode([]byte(`"password"`)); err != codec.ErrInvalidValue {
		t.Fatal(err)
	}
	badUTF8 := codec.Text[string](func(s string) (string, error) { return s, nil }, func(s string) (string, error) { return s, nil })
	if _, err := badUTF8.Encode("\xff"); err != codec.ErrInvalidValue {
		t.Fatal("accepted invalid UTF-8", err)
	}
}

type currency string

func TestTypedEnum(t *testing.T) {
	allowed := []currency{"AED", "USD"}
	c := codec.Enum(allowed...)
	allowed[0] = "changed"
	for _, v := range []currency{"AED", "USD"} {
		b, err := c.Encode(v)
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.Decode(b)
		if err != nil || got != v {
			t.Fatalf("enum roundtrip: %v %v", got, err)
		}
	}
	if _, err := c.Encode("EUR"); err != codec.ErrInvalidValue {
		t.Fatal(err)
	}
	for _, b := range []string{`"EUR"`, `null`, `1`, `"AED" "USD"`} {
		if _, err := c.Decode([]byte(b)); err != codec.ErrInvalidValue {
			t.Errorf("accepted enum %s: %v", b, err)
		}
	}
	ints := codec.Enum[uint64](0, math.MaxUint64)
	b, _ := json.Marshal(uint64(math.MaxUint64))
	if v, err := ints.Decode(b); err != nil || v != math.MaxUint64 {
		t.Fatalf("enum integer precision: %v %v", v, err)
	}
	for _, b := range []string{`null`, `0.0`, `"0"`, `-1`, `18446744073709551616`} {
		if _, err := ints.Decode([]byte(b)); err != codec.ErrInvalidValue {
			t.Errorf("accepted integer enum %s: %v", b, err)
		}
	}
}

type pointerEnum string

func (v *pointerEnum) MarshalJSON() ([]byte, error) {
	return json.Marshal("enum:" + string(*v))
}

func (v *pointerEnum) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	if !strings.HasPrefix(s, "enum:") {
		return errors.New("invalid enum representation")
	}
	*v = pointerEnum(strings.TrimPrefix(s, "enum:"))
	return nil
}

func TestEnumHonorsPairedPointerJSONMethods(t *testing.T) {
	c := codec.Enum[pointerEnum]("first", "second")
	b, err := c.Encode("first")
	if err != nil || string(b) != `"enum:first"` {
		t.Fatalf("pointer marshaler was skipped: %s %v", b, err)
	}
	v, err := c.Decode(b)
	if err != nil || v != "first" {
		t.Fatalf("pointer enum roundtrip: %v %v", v, err)
	}
	if _, err := c.Encode("other"); err != codec.ErrInvalidValue {
		t.Fatalf("unlisted value encoded: %v", err)
	}
	if _, err := c.Decode([]byte(`"enum:other"`)); err != codec.ErrInvalidValue {
		t.Fatalf("unlisted decoded value accepted: %v", err)
	}
}
