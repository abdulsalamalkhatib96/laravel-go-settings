package codec_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/codec"
)

func FuzzValidJSON(f *testing.F) {
	for _, s := range []string{
		`null`, `0`, `1e9000`, `"\\ud800"`, `"\uD83D\uDE00"`,
		`"\ud800"`, `{"a":1,"\u0061":2}`, `[{"x":"\\\""}]`,
		`{"array":[null,false,1],"string":"value"}`, `{} {}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 65536 || !codec.ValidJSON(data) {
			return
		}
		if !json.Valid(data) {
			t.Fatal("strict JSON accepted invalid JSON")
		}
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		var value any
		if err := d.Decode(&value); err != nil {
			t.Fatal(err)
		}
		canonical, err := json.Marshal(value)
		if err != nil || !codec.ValidJSON(canonical) {
			t.Fatalf("valid JSON did not survive canonicalization: %v", err)
		}
	})
}
