package codec_test

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/codec"
)

// This example type stores decimal digits exactly. Applications can supply
// their existing decimal library's String and Parse functions instead.
type exactDecimal string

func ExampleText_decimal() {
	pattern := regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
	parse := func(s string) (exactDecimal, error) {
		if !pattern.MatchString(s) {
			return "", errors.New("invalid decimal")
		}
		return exactDecimal(s), nil
	}
	c := codec.Text[exactDecimal](func(v exactDecimal) (string, error) {
		_, err := parse(string(v))
		return string(v), err
	}, parse)
	const digits = "12345678901234567890.12345678901234567890"
	b, err := c.Encode(exactDecimal(digits))
	if err != nil {
		panic(err)
	}
	v, err := c.Decode(b)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(b))
	fmt.Println(v)
	// Output:
	// "12345678901234567890.12345678901234567890"
	// 12345678901234567890.12345678901234567890
}

type uuid [16]byte

func ExampleText_uuid() {
	c := codec.Text[uuid](func(v uuid) (string, error) {
		s := hex.EncodeToString(v[:])
		return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:], nil
	}, func(s string) (uuid, error) {
		var v uuid
		if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
			return v, errors.New("invalid UUID")
		}
		b, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
		if err != nil || len(b) != len(v) {
			return v, errors.New("invalid UUID")
		}
		copy(v[:], b)
		return v, nil
	})
	v, err := c.Decode([]byte(`"550e8400-e29b-41d4-a716-446655440000"`))
	if err != nil {
		panic(err)
	}
	b, err := c.Encode(v)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(b))
	// Output:
	// "550e8400-e29b-41d4-a716-446655440000"
}
