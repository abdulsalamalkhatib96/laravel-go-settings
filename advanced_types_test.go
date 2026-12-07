package settings_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	settings "github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/codec"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
)

func advancedKey(group string) repository.GroupKey {
	return repository.GroupKey{Scope: "global", Group: group}
}

func advancedSnapshot[T any](t *testing.T, m *settings.Manager, d *settings.Definition[T]) settings.Snapshot[T] {
	t.Helper()
	s, err := settings.Load(context.Background(), m, d)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func advancedRecord(t *testing.T, r repository.Repository, group string) repository.Record {
	t.Helper()
	record, err := r.Load(context.Background(), advancedKey(group))
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func advancedRegister[T any](t *testing.T, m *settings.Manager, d *settings.Definition[T]) {
	t.Helper()
	if err := settings.Register(m, d); err != nil {
		t.Fatal(err)
	}
}

type advancedPresence struct {
	Enabled bool              `settings:"enabled"`
	Count   int               `settings:"count"`
	Text    string            `settings:"text"`
	Limit   *int              `settings:"limit"`
	Names   []string          `settings:"names"`
	Labels  map[string]string `settings:"labels"`
}

func TestAdvancedDefaultPresenceIsNotZeroValue(t *testing.T) {
	ctx := context.Background()
	limit := 9
	defaults := advancedPresence{true, 12, "default", &limit, []string{"default"}, map[string]string{"a": "default"}}
	r := memory.New()
	m := settings.New(r)
	d := settings.Define("presence", defaults)
	advancedRegister(t, m, d)
	// Define must take an independent snapshot of all mutable defaults.
	limit = 100
	defaults.Names[0] = "caller changed"
	defaults.Labels["a"] = "caller changed"
	s := advancedSnapshot(t, m, d)
	if !s.Value.Enabled || s.Value.Count != 12 || s.Value.Text != "default" || *s.Value.Limit != 9 || s.Value.Names[0] != "default" || s.Value.Labels["a"] != "default" {
		t.Fatalf("defaults not isolated: %#v", s.Value)
	}
	if _, err := r.Load(ctx, advancedKey("presence")); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("loading defaults created a record: %v", err)
	}
	_, err := r.Create(ctx, advancedKey("presence"), repository.Record{Values: map[string]json.RawMessage{
		"enabled": json.RawMessage("false"), "count": json.RawMessage("0"), "text": json.RawMessage(`""`),
		"limit": json.RawMessage("null"), "names": json.RawMessage("null"), "labels": json.RawMessage("null"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	s = advancedSnapshot(t, m, d)
	if s.Value.Enabled || s.Value.Count != 0 || s.Value.Text != "" || s.Value.Limit != nil || s.Value.Names != nil || s.Value.Labels != nil {
		t.Fatalf("explicit zero/null was replaced by defaults: %#v", s.Value)
	}
	if _, err = settings.Save(ctx, m, d, s); err != nil {
		t.Fatal(err)
	}
	record := advancedRecord(t, r, "presence")
	delete(record.Values, "count")
	delete(record.Values, "names")
	if _, err = r.CompareAndSwap(ctx, advancedKey("presence"), record.Version, record); err != nil {
		t.Fatal(err)
	}
	s = advancedSnapshot(t, m, d)
	if s.Value.Count != 12 || s.Value.Names[0] != "default" || s.Value.Enabled || s.Value.Limit != nil {
		t.Fatalf("missing-only fallback failed: %#v", s.Value)
	}
	s.Value.Names[0] = "snapshot changed"
	if next := advancedSnapshot(t, m, d); next.Value.Names[0] != "default" {
		t.Fatal("fallback defaults leaked between snapshots")
	}
}

func TestAdvancedScalarDecodeRejectsInvalidRepresentations(t *testing.T) {
	type value struct {
		Count uint64 `settings:"count"`
	}
	for _, raw := range []string{"null", `"12"`, "-1", "1.5", "18446744073709551616", "true", "[]", "{}", "1 2"} {
		t.Run(raw, func(t *testing.T) {
			r := memory.New()
			m := settings.New(r)
			d := settings.Define("scalar", value{Count: 3})
			advancedRegister(t, m, d)
			if _, err := r.Create(context.Background(), advancedKey("scalar"), repository.Record{Values: map[string]json.RawMessage{"count": json.RawMessage(raw)}}); err != nil {
				t.Fatal(err)
			}
			before := advancedRecord(t, r, "scalar")
			_, err := settings.Load(context.Background(), m, d)
			if !errors.Is(err, settings.ErrInvalidType) {
				t.Fatalf("expected typed decode failure for %s: %v", raw, err)
			}
			var fieldErr *settings.FieldError
			if !errors.As(err, &fieldErr) || fieldErr.Field != "count" || fieldErr.Code == "" {
				t.Fatalf("missing structured field error: %#v", err)
			}
			if after := advancedRecord(t, r, "scalar"); !reflect.DeepEqual(before, after) {
				t.Fatal("failed load changed persisted data")
			}
		})
	}
}

type advancedValidated struct {
	Minimum int `settings:"minimum"`
	Maximum int `settings:"maximum"`
}

func (v advancedValidated) Validate() error {
	if v.Minimum < 0 {
		return errors.New("secret-value-must-not-escape")
	}
	return nil
}

type advancedPointerValidated struct {
	Limit int `settings:"limit"`
}

func (v *advancedPointerValidated) Validate() error {
	if v.Limit < 0 {
		return errors.New("pointer-secret-must-not-escape")
	}
	return nil
}

func TestAdvancedValidatorsAndRulesRejectWritesAtomically(t *testing.T) {
	ctx := context.Background()
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted_%t", persisted), func(t *testing.T) {
			r := memory.New()
			m := settings.New(r)
			d := settings.Define("validation", advancedValidated{Minimum: 1, Maximum: 10}).
				WithValidator(func(v advancedValidated) error {
					if v.Maximum > 100 {
						return errors.New("explicit-secret-must-not-escape")
					}
					return nil
				}).
				WithRule("maximum", "range", func(v advancedValidated) bool { return v.Maximum >= v.Minimum })
			advancedRegister(t, m, d)
			s := advancedSnapshot(t, m, d)
			if persisted {
				var err error
				s, err = settings.Save(ctx, m, d, s)
				if err != nil {
					t.Fatal(err)
				}
			}
			before, beforeErr := r.Load(ctx, advancedKey("validation"))
			for _, invalid := range []advancedValidated{{Minimum: -1, Maximum: 10}, {Minimum: 1, Maximum: 101}, {Minimum: 20, Maximum: 10}} {
				s.Value = invalid
				_, err := settings.Save(ctx, m, d, s)
				if !errors.Is(err, settings.ErrInvalidValue) {
					t.Fatalf("invalid write accepted: %#v, %v", invalid, err)
				}
				if strings.Contains(fmt.Sprintf("%+v %#v", err, err), "secret") {
					t.Fatalf("validator error leaked: %v", err)
				}
				after, afterErr := r.Load(ctx, advancedKey("validation"))
				if !errors.Is(afterErr, beforeErr) || !reflect.DeepEqual(before, after) {
					t.Fatalf("invalid write mutated repository: %v, %v", beforeErr, afterErr)
				}
				if invalid.Minimum == 20 {
					var validationErr *settings.ValidationError
					if !errors.As(err, &validationErr) {
						t.Fatalf("expected structured validation error: %T", err)
					}
					found := false
					for _, violation := range validationErr.Violations {
						found = found || (violation.Field == "maximum" && violation.Code == "range")
					}
					if !found {
						t.Fatalf("field rule missing: %#v", validationErr.Violations)
					}
				}
			}
		})
	}
}

func TestAdvancedDefaultsAndPointerValidators(t *testing.T) {
	for _, d := range []*settings.Definition[advancedValidated]{
		settings.Define("bad_auto", advancedValidated{Minimum: -1}),
		settings.Define("bad_rule", advancedValidated{Minimum: 2, Maximum: 1}).WithRule("maximum", "range", func(v advancedValidated) bool { return v.Maximum >= v.Minimum }),
		settings.Define("bad_custom", advancedValidated{}).WithValidator(func(advancedValidated) error { return errors.New("private") }),
	} {
		if err := settings.Register(settings.New(memory.New()), d); !errors.Is(err, settings.ErrInvalidValue) {
			t.Fatalf("invalid default registered for %s: %v", d.Group(), err)
		}
	}
	r := memory.New()
	m := settings.New(r)
	d := settings.Define("pointer_validation", advancedPointerValidated{Limit: 1})
	advancedRegister(t, m, d)
	s := advancedSnapshot(t, m, d)
	s.Value.Limit = -1
	if _, err := settings.Save(context.Background(), m, d, s); !errors.Is(err, settings.ErrInvalidValue) || strings.Contains(fmt.Sprint(err), "pointer-secret") {
		t.Fatalf("pointer validator did not reject safely: %v", err)
	}
	if err := settings.Register(settings.New(memory.New()), settings.Define("pointer_default", advancedPointerValidated{Limit: -1})); !errors.Is(err, settings.ErrInvalidValue) {
		t.Fatalf("pointer validator skipped defaults: %v", err)
	}
}

func TestAdvancedWithRuleConfigurationAndImmutability(t *testing.T) {
	base := settings.Define("rule_config", advancedValidated{Minimum: 1, Maximum: 2})
	for _, d := range []*settings.Definition[advancedValidated]{
		base.WithRule("missing", "range", func(advancedValidated) bool { return true }),
		base.WithRule("maximum", "unsafe user error!", func(advancedValidated) bool { return true }),
		base.WithRule("maximum", "range", nil),
	} {
		if err := settings.Register(settings.New(memory.New()), d); !errors.Is(err, settings.ErrInvalidType) {
			t.Fatalf("invalid rule configuration accepted: %v", err)
		}
	}
	// Derived definitions must not add rules or errors to their original.
	advancedRegister(t, settings.New(memory.New()), base)
	groupRule := base.WithRule("", "group_range", func(v advancedValidated) bool { return v.Maximum >= v.Minimum })
	advancedRegister(t, settings.New(memory.New()), groupRule)
}

func TestAdvancedUnknownFieldPolicies(t *testing.T) {
	ctx := context.Background()
	type value struct {
		Count int `settings:"count"`
	}
	const unsafeName = "user-controlled-secret\nforged-log-entry"
	for _, reject := range []bool{false, true} {
		t.Run(fmt.Sprintf("reject_%t", reject), func(t *testing.T) {
			r := memory.New()
			m := settings.New(r)
			d := settings.Define("unknown", value{Count: 1})
			if reject {
				d = settings.Define("unknown", value{Count: 1}, settings.WithUnknownFields(settings.RejectUnknownFields))
			}
			advancedRegister(t, m, d)
			_, err := r.Create(ctx, advancedKey("unknown"), repository.Record{
				Values: map[string]json.RawMessage{"count": json.RawMessage("2"), unsafeName: json.RawMessage(`{"future": [1, 2]}`)},
				Locked: map[string]bool{unsafeName: true},
			})
			if err != nil {
				t.Fatal(err)
			}
			s, err := settings.Load(ctx, m, d)
			if reject {
				if !errors.Is(err, settings.ErrInvalidType) || strings.Contains(fmt.Sprintf("%v %#v", err, err), "user-controlled-secret") {
					t.Fatalf("unknown field not rejected safely: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			s.Value.Count = 3
			if _, err = settings.Save(ctx, m, d, s); err != nil {
				t.Fatal(err)
			}
			after := advancedRecord(t, r, "unknown")
			if string(after.Values[unsafeName]) != `{"future": [1, 2]}` || !after.Locked[unsafeName] {
				t.Fatal("saving known fields destroyed unknown values or locks")
			}
		})
	}
}

type advancedNested struct {
	Child struct {
		Count int    `json:"count"`
		Name  string `json:"name"`
	} `settings:"child"`
}

func TestAdvancedStrictNestedJSON(t *testing.T) {
	for _, raw := range []string{
		`{"count":null,"name":"ok"}`,
		`{"count":"1","name":"ok"}`,
		`{"Count":1,"name":"ok"}`,
		`{"count":1,"name":"ok","private-secret-key":true}`,
		`{"count":1,"count":2,"name":"ok"}`,
		`{"count":1,"co\u0075nt":2,"name":"ok"}`,
	} {
		t.Run(raw, func(t *testing.T) {
			r := memory.New()
			m := settings.New(r)
			d := settings.Define("nested", advancedNested{}, settings.WithStrictJSON())
			advancedRegister(t, m, d)
			if _, err := r.Create(context.Background(), advancedKey("nested"), repository.Record{Values: map[string]json.RawMessage{"child": json.RawMessage(raw)}}); err != nil {
				t.Fatal(err)
			}
			_, err := settings.Load(context.Background(), m, d)
			if !errors.Is(err, settings.ErrInvalidType) || strings.Contains(fmt.Sprint(err), "private-secret-key") {
				t.Fatalf("nested input not rejected safely: %v", err)
			}
		})
	}
	// Compatibility mode keeps encoding/json's unknown nested-field behavior.
	r := memory.New()
	m := settings.New(r)
	d := settings.Define("nested_compat", advancedNested{})
	advancedRegister(t, m, d)
	if _, err := r.Create(context.Background(), advancedKey("nested_compat"), repository.Record{Values: map[string]json.RawMessage{"child": json.RawMessage(`{"count":2,"name":"ok","future":true}`)}}); err != nil {
		t.Fatal(err)
	}
	if s := advancedSnapshot(t, m, d); s.Value.Child.Count != 2 || s.Value.Child.Name != "ok" {
		t.Fatalf("compatibility decode failed: %#v", s.Value)
	}
}

type advancedJSONID string

func (v *advancedJSONID) MarshalJSON() ([]byte, error) {
	return json.Marshal("id:" + string(*v))
}

func (v *advancedJSONID) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	if !strings.HasPrefix(s, "id:") {
		return errors.New("invalid id")
	}
	*v = advancedJSONID(strings.TrimPrefix(s, "id:"))
	return nil
}

func TestAdvancedNativeJSONInterfacesAndTime(t *testing.T) {
	type value struct {
		ID   advancedJSONID `settings:"id"`
		When time.Time      `settings:"when"`
		Wait time.Duration  `settings:"wait"`
	}
	when := time.Date(2026, 12, 7, 13, 14, 15, 123456789, time.UTC)
	r := memory.New()
	m := settings.New(r)
	d := settings.Define("native", value{ID: "abc", When: when, Wait: 90 * time.Second})
	advancedRegister(t, m, d)
	s := advancedSnapshot(t, m, d)
	if s.Value.ID != "abc" || !s.Value.When.Equal(when) || s.Value.Wait != 90*time.Second {
		t.Fatalf("native defaults did not roundtrip: %#v", s.Value)
	}
	if _, err := settings.Save(context.Background(), m, d, s); err != nil {
		t.Fatal(err)
	}
	record := advancedRecord(t, r, "native")
	if string(record.Values["id"]) != `"id:abc"` || string(record.Values["wait"]) != "90000000000" || string(record.Values["when"]) != `"2026-12-07T13:14:15.123456789Z"` {
		t.Fatalf("native wire representation changed: %s / %s / %s", record.Values["id"], record.Values["wait"], record.Values["when"])
	}
}

func TestAdvancedRegistrySnapshotDoesNotChangeDefinedSchema(t *testing.T) {
	type value struct {
		Wait time.Duration `settings:"wait"`
	}
	r := codec.NewRegistry()
	before := settings.Define("before_codec", value{Wait: time.Second}, settings.WithCodecs(r))
	if err := codec.Register[time.Duration](r, codec.Duration{}); err != nil {
		t.Fatal(err)
	}
	after := settings.Define("after_codec", value{Wait: time.Second}, settings.WithCodecs(r))
	repo := memory.New()
	m := settings.New(repo)
	for _, tc := range []struct {
		d    *settings.Definition[value]
		want string
	}{{before, "1000000000"}, {after, `"1s"`}} {
		advancedRegister(t, m, tc.d)
		if _, err := settings.Save(context.Background(), m, tc.d, advancedSnapshot(t, m, tc.d)); err != nil {
			t.Fatal(err)
		}
		if got := string(advancedRecord(t, repo, tc.d.Group()).Values["wait"]); got != tc.want {
			t.Fatalf("registry mutation changed existing schema: got %s, want %s", got, tc.want)
		}
	}
}

type advancedSecret string

func TestAdvancedCustomCodecEncryptionLocksAndIsolation(t *testing.T) {
	ctx := context.Background()
	reg := codec.NewRegistry()
	secretCodec := codec.Text(func(v advancedSecret) (string, error) { return "wire:" + string(v), nil }, func(v string) (advancedSecret, error) {
		if !strings.HasPrefix(v, "wire:") {
			return "", errors.New("private-secret-decoder-error")
		}
		return advancedSecret(strings.TrimPrefix(v, "wire:")), nil
	})
	if err := codec.Register[advancedSecret](reg, secretCodec); err != nil {
		t.Fatal(err)
	}
	type value struct {
		Secret advancedSecret `settings:"secret" encrypted:"true"`
		Tags   []string       `settings:"tags"`
	}
	keyring, err := encryption.New("key", map[string][]byte{"key": make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	r := memory.New()
	m := settings.New(r, settings.WithEncryption(keyring))
	d := settings.Define("codec_secret", value{Secret: "private-token", Tags: []string{"original"}}, settings.WithCodecs(reg))
	advancedRegister(t, m, d)
	s, err := settings.Save(ctx, m, d, advancedSnapshot(t, m, d))
	if err != nil {
		t.Fatal(err)
	}
	if s.Value.Secret != "private-token" {
		t.Fatal("custom secret did not roundtrip")
	}
	record := advancedRecord(t, r, "codec_secret")
	if bytes.Contains(record.Values["secret"], []byte("private-token")) || bytes.Contains(record.Values["secret"], []byte("wire:")) {
		t.Fatal("codec output persisted before encryption")
	}
	exported, err := settings.Export(ctx, m, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := exported["secret"]; exists {
		t.Fatal("encrypted custom value exported")
	}
	s.Value.Tags[0] = "caller mutation"
	if next := advancedSnapshot(t, m, d); next.Value.Tags[0] != "original" {
		t.Fatal("saved snapshot aliased persisted values")
	}
	if err = settings.Lock(ctx, m, d, "secret"); err != nil {
		t.Fatal(err)
	}
	s = advancedSnapshot(t, m, d)
	s.Value.Tags[0] = "allowed update"
	if _, err = settings.Save(ctx, m, d, s); err != nil {
		t.Fatalf("unchanged locked custom value blocked save: %v", err)
	}
	s = advancedSnapshot(t, m, d)
	before := advancedRecord(t, r, "codec_secret")
	s.Value.Secret = "changed-token"
	if _, err = settings.Save(ctx, m, d, s); !errors.Is(err, settings.ErrLockedSetting) {
		t.Fatalf("locked custom value changed: %v", err)
	}
	if after := advancedRecord(t, r, "codec_secret"); !reflect.DeepEqual(before, after) {
		t.Fatal("failed locked save changed record")
	}
}

type advancedBroken int

type advancedBrokenCodec struct{}

func (advancedBrokenCodec) Encode(v advancedBroken) ([]byte, error) {
	if v == 2 {
		return nil, errors.New("encoder-private-value")
	}
	return json.Marshal(int(v))
}

func (advancedBrokenCodec) Decode(data []byte) (advancedBroken, error) {
	var v int
	if err := json.Unmarshal(data, &v); err != nil || v == 3 {
		return 0, errors.New("decoder-private-value")
	}
	return advancedBroken(v), nil
}

func TestAdvancedCodecRoundtripFailureNeverCommits(t *testing.T) {
	type value struct {
		Number advancedBroken `settings:"number"`
	}
	reg := codec.NewRegistry()
	if err := codec.Register[advancedBroken](reg, advancedBrokenCodec{}); err != nil {
		t.Fatal(err)
	}
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted_%t", persisted), func(t *testing.T) {
			r := memory.New()
			m := settings.New(r)
			d := settings.Define("broken_codec", value{Number: 1}, settings.WithCodecs(reg))
			advancedRegister(t, m, d)
			s := advancedSnapshot(t, m, d)
			if persisted {
				var err error
				s, err = settings.Save(context.Background(), m, d, s)
				if err != nil {
					t.Fatal(err)
				}
			}
			before, beforeErr := r.Load(context.Background(), advancedKey("broken_codec"))
			for _, invalid := range []advancedBroken{2, 3} {
				s.Value.Number = invalid
				_, err := settings.Save(context.Background(), m, d, s)
				if err == nil || strings.Contains(fmt.Sprintf("%+v %#v", err, err), "private-value") {
					t.Fatalf("codec failure was accepted or exposed: %v", err)
				}
				after, afterErr := r.Load(context.Background(), advancedKey("broken_codec"))
				if !errors.Is(afterErr, beforeErr) || !reflect.DeepEqual(before, after) {
					t.Fatal("failed codec roundtrip changed repository")
				}
			}
		})
	}
}

type advancedCommitObserver struct {
	repository.Repository
	committed *atomic.Bool
}

func (r advancedCommitObserver) Create(ctx context.Context, key repository.GroupKey, value repository.Record) (repository.Record, error) {
	v, err := r.Repository.Create(ctx, key, value)
	if err == nil {
		r.committed.Store(true)
	}
	return v, err
}

func (r advancedCommitObserver) CompareAndSwap(ctx context.Context, key repository.GroupKey, version uint64, value repository.Record) (repository.Record, error) {
	v, err := r.Repository.CompareAndSwap(ctx, key, version, value)
	if err == nil {
		r.committed.Store(true)
	}
	return v, err
}

type advancedObserved int

type advancedObservedCodec struct {
	committed *atomic.Bool
	after     *atomic.Int64
}

func (c advancedObservedCodec) Encode(v advancedObserved) ([]byte, error) {
	if c.committed.Load() {
		c.after.Add(1)
	}
	return json.Marshal(int(v))
}

func (c advancedObservedCodec) Decode(b []byte) (advancedObserved, error) {
	if c.committed.Load() {
		c.after.Add(1)
	}
	var v int
	err := json.Unmarshal(b, &v)
	return advancedObserved(v), err
}

func TestAdvancedSaveHasNoFallibleUserCallbacksAfterCommit(t *testing.T) {
	type value struct {
		Number advancedObserved `settings:"number"`
	}
	var committed atomic.Bool
	var callsAfterCommit atomic.Int64
	reg := codec.NewRegistry()
	if err := codec.Register[advancedObserved](reg, advancedObservedCodec{&committed, &callsAfterCommit}); err != nil {
		t.Fatal(err)
	}
	r := advancedCommitObserver{Repository: memory.New(), committed: &committed}
	m := settings.New(r)
	d := settings.Define("callback_order", value{Number: 1}, settings.WithCodecs(reg)).WithValidator(func(value) error {
		if committed.Load() {
			callsAfterCommit.Add(1)
			return errors.New("validation happened after commit")
		}
		return nil
	})
	advancedRegister(t, m, d)
	s := advancedSnapshot(t, m, d)
	for i := 0; i < 2; i++ {
		committed.Store(false)
		var err error
		s, err = settings.Save(context.Background(), m, d, s)
		if err != nil || !committed.Load() || callsAfterCommit.Load() != 0 {
			t.Fatalf("Save performed fallible work after commit: callbacks=%d, committed=%v, err=%v", callsAfterCommit.Load(), committed.Load(), err)
		}
		if s.Version != uint64(i+1) || s.Value.Number != 1 {
			t.Fatalf("incorrect returned snapshot: version=%d, number=%d", s.Version, s.Value.Number)
		}
	}
}

type advancedMutatingValidator struct {
	Count int               `settings:"count"`
	Names []string          `settings:"names"`
	Limit *int              `settings:"limit"`
	Tags  map[string]string `settings:"tags"`
}

func (v *advancedMutatingValidator) Validate() error {
	// Application validators are required to be pure. This deliberately broken
	// validator verifies that accidental mutations cannot alter persisted data
	// or the snapshot returned by the settings library.
	v.Count = -99
	v.Names[0] = "validator mutation"
	*v.Limit = -99
	v.Tags["a"] = "validator mutation"
	return nil
}

func TestAdvancedValidationUsesAnIsolatedCopy(t *testing.T) {
	limit := 7
	defaults := advancedMutatingValidator{Count: 4, Names: []string{"original"}, Limit: &limit, Tags: map[string]string{"a": "original"}}
	r := memory.New()
	m := settings.New(r)
	d := settings.Define("isolated_validator", defaults)
	advancedRegister(t, m, d)
	for i := 0; i < 2; i++ {
		s := advancedSnapshot(t, m, d)
		if !reflect.DeepEqual(s.Value, defaults) {
			t.Fatalf("validation changed loaded snapshot: %#v", s.Value)
		}
		saved, err := settings.Save(context.Background(), m, d, s)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(saved.Value, defaults) || !reflect.DeepEqual(s.Value, defaults) || limit != 7 {
			t.Fatalf("validation changed save/caller data: %#v / %#v", saved.Value, s.Value)
		}
	}
}

type advancedNormalized int

type advancedNormalizingCodec struct{}

func (advancedNormalizingCodec) Encode(v advancedNormalized) ([]byte, error) {
	return json.Marshal(int(v))
}

func (advancedNormalizingCodec) Decode(data []byte) (advancedNormalized, error) {
	var n int
	if err := json.Unmarshal(data, &n); err != nil {
		return 0, err
	}
	if n == 5 {
		n = 100
	}
	return advancedNormalized(n), nil
}

func TestAdvancedValidateTheDecodedWireValueBeforeWrite(t *testing.T) {
	type value struct {
		Count advancedNormalized `settings:"count"`
	}
	reg := codec.NewRegistry()
	if err := codec.Register[advancedNormalized](reg, advancedNormalizingCodec{}); err != nil {
		t.Fatal(err)
	}
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted_%t", persisted), func(t *testing.T) {
			r := memory.New()
			m := settings.New(r)
			d := settings.Define("wire_validation", value{Count: 1}, settings.WithCodecs(reg)).
				WithRule("count", "maximum", func(v value) bool { return v.Count <= 10 })
			advancedRegister(t, m, d)
			s := advancedSnapshot(t, m, d)
			if persisted {
				var err error
				s, err = settings.Save(context.Background(), m, d, s)
				if err != nil {
					t.Fatal(err)
				}
			}
			before, beforeErr := r.Load(context.Background(), advancedKey("wire_validation"))
			// The Go input passes the rule, but its decoded wire value does not.
			s.Value.Count = 5
			if _, err := settings.Save(context.Background(), m, d, s); !errors.Is(err, settings.ErrInvalidValue) {
				t.Fatalf("unvalidated decoded value was committed: %v", err)
			}
			after, afterErr := r.Load(context.Background(), advancedKey("wire_validation"))
			if !errors.Is(afterErr, beforeErr) || !reflect.DeepEqual(before, after) {
				t.Fatal("invalid decoded value changed repository")
			}
		})
	}
}

func TestAdvancedRequiredDoesNotRejectFalseOrZero(t *testing.T) {
	type value struct {
		Enabled bool `settings:"enabled" required:"true"`
		Count   int  `settings:"count" required:"true"`
		Limit   *int `settings:"limit" required:"true"`
	}
	zero := 0
	m := settings.New(memory.New())
	d := settings.Define("required_zero", value{Limit: &zero})
	advancedRegister(t, m, d)
	s := advancedSnapshot(t, m, d)
	if _, err := settings.Save(context.Background(), m, d, s); err != nil {
		t.Fatalf("required rejected valid zero values: %v", err)
	}
	s = advancedSnapshot(t, m, d)
	s.Value.Limit = nil
	if _, err := settings.Save(context.Background(), m, d, s); !errors.Is(err, settings.ErrMissingSetting) {
		t.Fatalf("required accepted null: %v", err)
	}
}

func TestAdvancedUnsupportedTypesFailAtRegistration(t *testing.T) {
	type dynamic struct {
		Value any `settings:"value"`
	}
	type channel struct {
		Value chan int `settings:"value"`
	}
	type callback struct {
		Value func() `settings:"value"`
	}
	type numericKeys struct {
		Value map[int]string `settings:"value"`
	}
	type malformedTag struct {
		Value bool `settings:"value" required:"tru"`
	}
	for name, register := range map[string]func() error{
		"interface": func() error {
			return settings.Register(settings.New(memory.New()), settings.Define("unsupported", dynamic{}))
		},
		"channel": func() error {
			return settings.Register(settings.New(memory.New()), settings.Define("unsupported", channel{}))
		},
		"function": func() error {
			return settings.Register(settings.New(memory.New()), settings.Define("unsupported", callback{}))
		},
		"non_string_keys": func() error {
			return settings.Register(settings.New(memory.New()), settings.Define("unsupported", numericKeys{}))
		},
		"malformed_tag": func() error {
			return settings.Register(settings.New(memory.New()), settings.Define("unsupported", malformedTag{}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := register(); !errors.Is(err, settings.ErrInvalidType) {
				t.Fatalf("unsupported schema accepted: %v", err)
			}
		})
	}
}

type advancedMessage interface {
	Message() string
}

type advancedConcreteMessage string

func (v advancedConcreteMessage) Message() string { return string(v) }

type advancedInterfaceCodec struct{}

func (advancedInterfaceCodec) Encode(v advancedMessage) ([]byte, error) {
	if v == nil {
		return []byte("null"), nil
	}
	return json.Marshal(v.Message())
}

func (advancedInterfaceCodec) Decode(data []byte) (advancedMessage, error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, nil
	}
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	return advancedConcreteMessage(value), nil
}

func TestAdvancedExplicitInterfaceCodecAcceptsConcreteAndNil(t *testing.T) {
	type value struct {
		Message advancedMessage `settings:"message"`
	}
	reg := codec.NewRegistry()
	if err := codec.Register[advancedMessage](reg, advancedInterfaceCodec{}); err != nil {
		t.Fatal(err)
	}
	r := memory.New()
	m := settings.New(r)
	d := settings.Define("interface_codec", value{Message: advancedConcreteMessage("default")}, settings.WithCodecs(reg))
	advancedRegister(t, m, d)
	s := advancedSnapshot(t, m, d)
	if s.Value.Message == nil || s.Value.Message.Message() != "default" {
		t.Fatalf("concrete implementation failed to decode into interface: %#v", s.Value)
	}
	s, err := settings.Save(context.Background(), m, d, s)
	if err != nil {
		t.Fatal(err)
	}
	s.Value.Message = nil
	if _, err = settings.Save(context.Background(), m, d, s); err != nil {
		t.Fatalf("nil interface failed to roundtrip: %v", err)
	}
	if got := advancedSnapshot(t, m, d); got.Value.Message != nil {
		t.Fatalf("null interface replaced with default: %#v", got.Value)
	}
	if raw := advancedRecord(t, r, "interface_codec").Values["message"]; string(raw) != "null" {
		t.Fatalf("nil interface did not persist null: %s", raw)
	}
}
