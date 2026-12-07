package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/codec"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
)

type requiredToken string

type requiredTokenSettings struct {
	Token requiredToken `settings:"token" required:"true"`
}

func requiredTokenRegistry(t *testing.T) *codec.Registry {
	t.Helper()
	r := codec.NewRegistry()
	err := codec.Register[requiredToken](r, codec.Text(func(v requiredToken) (string, error) {
		return "token:" + string(v), nil
	}, func(v string) (requiredToken, error) {
		if !strings.HasPrefix(v, "token:") {
			return "", errors.New("invalid token marker")
		}
		return requiredToken(strings.TrimPrefix(v, "token:")), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRequiredLogicalEmptyStringCannotBeHiddenByCodec(t *testing.T) {
	reg := requiredTokenRegistry(t)
	invalid := settings.Define("required_token", requiredTokenSettings{}, settings.WithCodecs(reg))
	if err := settings.Register(settings.New(memory.New()), invalid); !errors.Is(err, settings.ErrMissingSetting) {
		t.Fatalf("encoded marker hid empty default: %v", err)
	}
	ctx := context.Background()
	r := memory.New()
	m := settings.New(r)
	d := settings.Define("required_token", requiredTokenSettings{Token: "initial"}, settings.WithCodecs(reg))
	if err := settings.Register(m, d); err != nil {
		t.Fatal(err)
	}
	s, err := settings.Load(ctx, m, d)
	if err != nil {
		t.Fatal(err)
	}
	s, err = settings.Save(ctx, m, d, s)
	if err != nil || s.Value.Token != "initial" {
		t.Fatalf("nonempty required codec failed: %q %v", s.Value.Token, err)
	}
	key := repository.GroupKey{Scope: "global", Group: "required_token"}
	before, err := r.Load(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	s.Value.Token = ""
	if _, err := settings.Save(ctx, m, d, s); !errors.Is(err, settings.ErrMissingSetting) {
		t.Fatalf("encoded marker hid empty Save value: %v", err)
	}
	after, err := r.Load(ctx, key)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("failed required Save changed record: %v", err)
	}
	corrupt := before.Clone()
	corrupt.Values["token"] = json.RawMessage(`"token:"`)
	if _, err := r.CompareAndSwap(ctx, key, before.Version, corrupt); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Load(ctx, m, d); !errors.Is(err, settings.ErrMissingSetting) {
		t.Fatalf("decoded marker hid empty Load value: %v", err)
	}
}

// This codec deliberately maps a non-nil zero pointer to the same non-null
// wire marker as nil. The settings layer must enforce required after decoding.
type requiredPointerCodec struct{}

func (requiredPointerCodec) Encode(v *int) ([]byte, error) {
	if v == nil || *v == 0 {
		return []byte(`"none"`), nil
	}
	return json.Marshal(strconv.Itoa(*v))
}

func (requiredPointerCodec) Decode(data []byte) (*int, error) {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if s == "none" {
		return nil, nil
	}
	v, err := strconv.Atoi(s)
	return &v, err
}

type requiredPointerSettings struct {
	Limit *int `settings:"limit" required:"true"`
}

func TestRequiredLogicalNilCannotBeHiddenByCodec(t *testing.T) {
	reg := codec.NewRegistry()
	if err := codec.Register[*int](reg, requiredPointerCodec{}); err != nil {
		t.Fatal(err)
	}
	invalid := settings.Define("required_pointer", requiredPointerSettings{}, settings.WithCodecs(reg))
	if err := settings.Register(settings.New(memory.New()), invalid); !errors.Is(err, settings.ErrMissingSetting) {
		t.Fatalf("non-null marker hid nil default: %v", err)
	}
	for _, persisted := range []bool{false, true} {
		t.Run(strconv.FormatBool(persisted), func(t *testing.T) {
			ctx := context.Background()
			r := memory.New()
			m := settings.New(r)
			positive := 7
			d := settings.Define("required_pointer", requiredPointerSettings{Limit: &positive}, settings.WithCodecs(reg))
			if err := settings.Register(m, d); err != nil {
				t.Fatal(err)
			}
			s, err := settings.Load(ctx, m, d)
			if err != nil {
				t.Fatal(err)
			}
			if persisted {
				s, err = settings.Save(ctx, m, d, s)
				if err != nil || s.Value.Limit == nil || *s.Value.Limit != 7 {
					t.Fatalf("nonempty required pointer failed: %v", err)
				}
			}
			key := repository.GroupKey{Scope: "global", Group: "required_pointer"}
			before, beforeErr := r.Load(ctx, key)
			zero := 0
			for _, bad := range []*int{nil, &zero} {
				s.Value.Limit = bad
				if _, err := settings.Save(ctx, m, d, s); !errors.Is(err, settings.ErrMissingSetting) {
					t.Fatalf("non-null marker hid nil Save value: %v", err)
				}
				after, afterErr := r.Load(ctx, key)
				if !errors.Is(afterErr, beforeErr) || !reflect.DeepEqual(before, after) {
					t.Fatal("failed required Save changed record")
				}
			}
			badRecord := repository.Record{Values: map[string]json.RawMessage{"limit": json.RawMessage(`"none"`)}}
			if persisted {
				_, err = r.CompareAndSwap(ctx, key, before.Version, badRecord)
			} else {
				_, err = r.Create(ctx, key, badRecord)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := settings.Load(ctx, m, d); !errors.Is(err, settings.ErrMissingSetting) {
				t.Fatalf("non-null marker hid nil Load value: %v", err)
			}
		})
	}
}
