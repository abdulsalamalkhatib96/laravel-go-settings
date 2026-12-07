# Types, codecs and validation

The v0.6 development milestone adds explicit codecs and validation without
adding third-party dependencies to the core module. Go 1.23 remains supported.
The runnable [advanced example](../examples/advanced/main.go) combines these APIs:

```sh
go run ./examples/advanced
```

## Supported values

| Go value | Default representation / policy |
| --- | --- |
| Strings, booleans, signed/unsigned integers, floats | Native JSON; no implicit string-to-number or boolean conversion |
| Named scalar types | Native JSON; use `codec.Enum` or a rule to restrict constants |
| Slices and `map[string]T` | Native JSON; nil is distinct from an empty container |
| Arrays | JSON arrays of exactly the declared length |
| Nested structs | Native JSON field names and tags; unsupported or ambiguous layouts fail registration |
| Pointers | Nullable; explicit null stays nil |
| `time.Time` | Native JSON methods; use a pointer if null is allowed |
| `time.Duration` | Integer nanoseconds by default; opt into `codec.Duration` for strings |
| `*time.Location` | Register `codec.Location`; native JSON cannot represent the zone correctly |
| Decimal, UUID, application types | Native JSON/Text interfaces or an explicit typed codec |

Interfaces, functions, channels, complex numbers, unsafe pointers, maps with
non-string keys, and structs without persisted fields are rejected in native
schemas, including inside nil containers. An explicit codec can own an otherwise
unsupported type, including an interface. Go assignability still applies; the
library never converts one registered Go type into another.

Native `json.Marshaler`/`json.Unmarshaler` and
`encoding.TextMarshaler`/`encoding.TextUnmarshaler` pairs are supported, including
pointer receivers. A registered codec takes precedence for its exact setting
type. Custom JSON/Text methods and codecs own their internal schema and must
preserve the intended logical value on a round trip.

## Register codecs before defining settings

```go
type Mode string
const (
    Live Mode = "live"
    Test Mode = "test"
)

type PaymentSettings struct {
    Enabled bool          `settings:"enabled"`
    Timeout time.Duration `settings:"timeout"`
    Zone    *time.Location `settings:"zone"`
    Mode    Mode          `settings:"mode"`
}

registry := codec.NewRegistry()
if err := codec.Register(registry, codec.Duration{}); err != nil { return err }
if err := codec.Register(registry, codec.Location{}); err != nil { return err }
if err := codec.Register(registry, codec.Enum(Live, Test)); err != nil { return err }

definition := settings.Define("payments", PaymentSettings{
    Enabled: true, Timeout: 30 * time.Second, Zone: time.UTC, Mode: Test,
}, settings.WithCodecs(registry))
```

`Define` applies its options **before** serializing defaults. It snapshots the
registry's bindings and the default values. Registering another codec later
does not change an existing definition. Duplicate registrations, nil codecs and
invalid built-in codec configurations return errors.

Registry lookup is exact: `time.Duration`, a distinct named duration type, and
`*time.Duration` are separate Go types. Codecs apply to a whole top-level setting;
they do not recursively replace nested fields or slice elements. For nested
custom values, implement native JSON methods on that type or register a codec
for the whole containing setting.

Registries are safe for concurrent use. Codec implementations are shared by
snapshots: keep their configuration immutable, make methods concurrency-safe,
and do not mutate or retain mutable input/output references. Each Decode must
return independently owned mutable values, not a shared cached pointer or map.
Byte buffers are
copied at the adapter boundary. Panics in application callbacks are not recovered.

### Duration and timezone compatibility

Without a duration codec, existing numeric nanosecond storage is unchanged.
`codec.Duration{}` writes values such as `"1m30s"` and reads both duration strings
and legacy integer nanoseconds. Fractional JSON numbers, exponent notation, numeric strings,
overflow, and null are rejected. Zero is written as `"0s"`. Readers from older
versions cannot read the new string representation: deploy compatible readers
before enabling string writes, or migrate explicitly.

`codec.Location{}` handles nullable `*time.Location` using an IANA identifier.
Use `time.LoadLocation`; `time.Local`, unnamed and custom fixed zones are not
portable and are rejected. The host needs zone data; applications can import
`time/tzdata` to embed it. Encoding conservatively compares the location with a
fresh canonical load. A location loaded before a zone-data or transition-cache
change can be rejected; reload it before saving. A native `time.Location` value
is deliberately not serialized as an empty object.

### Decimal and UUID adapters

Use the application's existing type and parser with `codec.Text`:

```go
decimalCodec := codec.Text[Decimal](
    func(v Decimal) (string, error) { return v.String(), nil },
    ParseDecimal,
)
if err := codec.Register(registry, decimalCodec); err != nil { return err }
```

Here `Decimal` and `ParseDecimal` are application-owned identifiers, not symbols
exported by this library. No conversion through `float64` is involved. Parsing,
scale limits, normalization, arithmetic and rounding remain the application's
decimal type's responsibilities. UUID support follows the same adapter pattern.
The [executable text-codec examples](../codec/example_test.go) demonstrate exact
decimal digits beyond floating-point precision and UUID string round trips using
only the standard library. Their small example types are not arithmetic or UUID
generation libraries.

## Validation

Implement `Validate() error` on the settings struct or its pointer for group-level
constraints. It is automatically called on decoded defaults during `Register`,
on `Load`/`Refresh`, and before `Save`/`Update` writes:

```go
func (p PaymentSettings) Validate() error {
    if p.Timeout <= 0 {
        return errors.New("timeout must be positive")
    }
    return nil
}
```

`WithValidator(func(T) error)` remains supported and runs alongside automatic
validation. `WithRule` adds named predicates with useful, safe error details:

```go
definition := settings.Define("limits", Limits{MinDeposit: 100, MaxDeposit: 10000}).
    WithRule("min_deposit", "positive", func(v Limits) bool {
        return v.MinDeposit > 0
    }).
    WithRule("max_deposit", "range", func(v Limits) bool {
        return v.MaxDeposit >= v.MinDeposit
    })
```

Use the declared `settings` name for a field rule, or `""` for a group rule.
Codes are static lowercase identifiers, not error messages or input values.
Invalid names, codes and nil predicates fail registration. All failed predicates
are collected. Builder methods return a new definition: register that returned
pointer. Validation methods on nested structs are not automatically invoked;
call them from the group's validator when needed.

Validators must be pure, deterministic and concurrency-safe. They receive a
separate decoded value so accidental mutation cannot change the returned
snapshot or persisted candidate. The library never retains arbitrary validator
or codec error messages, which can contain secrets. Automatic `Validate` and
`WithValidator` failures are identified by the codes `validate` and `validator`.

### Errors and write atomicity

```go
var validation *settings.ValidationError
var field *settings.FieldError
switch {
case errors.As(err, &validation):
    // validation.Violations contains only declared Field and Code identifiers.
case errors.As(err, &field):
    // field.Field and field.Code identify a schema/encoding/decoding failure.
case errors.Is(err, settings.ErrVersionConflict):
    // Reload and decide whether retrying the application update is safe.
}
```

`ValidationError` unwraps to `ErrInvalidValue`. `FieldError` unwraps to the
appropriate existing sentinel: `ErrInvalidType`, `ErrInvalidValue`, or
`ErrMissingSetting`. Unknown names read from storage are deliberately omitted
from errors. Do not log `Snapshot.Value` or application input alongside an error.

Save encodes the candidate, decodes that wire representation and validates it
**before** writing. Codec failures, invalid decoded values and failed rules do
not create or update a record. After a successful Create/CAS, Save returns the
already validated candidate with the repository's version and timestamp; it does
not invoke application decoders or validators again. Repository transport errors
can still have an ambiguous commit outcome, as with any remote database write.

## Missing, null and zero values

| Stored state | Result |
| --- | --- |
| Setting absent | Use that setting's serialized default |
| `false`, `0`, `""` | Keep the value; do not use a default |
| `null` for pointer, map or slice | Keep nil, unless the setting is required |
| `null` for a native scalar or struct | Decode error, including inside nested values |
| Invalid type, overflow, invalid JSON | Error; do not fall back to a default |
| Unknown top-level setting | Preserve on Save by default, exclude from typed value and Export |

`required:"true"` rejects nil and empty strings, including pointer values and
values transformed by codecs. It does not reject false, zero, or empty non-nil
containers. Add a rule for positive numbers, nonempty collections or domain
constraints. Required defaults must themselves be valid. No separate "unset"
wrapper is added: absence in storage means default fallback; pointers express
explicit null in the typed value.

## JSON and schema policies

Known setting JSON always rejects duplicate object members (including equivalent
escaped names), trailing values, invalid UTF-8, unpaired Unicode surrogates and
more than 256 nested containers. Integer precision is not routed through
floating point. Native Go strings still use the standard encoder's UTF-8
normalization; custom codecs can enforce stricter input requirements.

`settings.WithUnknownFields(settings.RejectUnknownFields)` rejects unknown
top-level settings. The default preserves these fields for compatible rolling
deployments. This does not make nested struct schemas extensible: without
`WithStrictJSON`, nested unknown members follow `encoding/json` and are ignored,
so re-encoding that setting drops them.

`settings.WithStrictJSON()` separately rejects unknown nested native struct
members and case-insensitive key aliases. JSON tags are respected, including
explicit `,string` tags. Custom JSON methods and codecs remain responsible for
their internal schema. Use a map or a dedicated codec when nested extensions
must survive round trips.

Native wire details follow the active Go standard library. For example, named
pointer types combined with `json:",string"` differ between Go 1.23 and newer
releases. Prefer ordinary pointers or an explicit codec when a wire format must
stay identical across Go versions.

Compared with v0.5, malformed scalar nulls, ambiguous JSON, mismatched array
lengths and unsupported schema layouts now fail explicitly. Review old stored
data before adopting these stricter checks. Top-level unknown preservation and
default numeric durations remain compatible. Codecs do not change the encryption
envelope or repository format: serialization happens before encryption, and
decryption happens before decoding and validation.
