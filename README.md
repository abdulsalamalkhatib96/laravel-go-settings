# Laravel Go Settings

Strongly typed, runtime-editable settings for Go applications. Independent of the web framework.

**Development preview — not a stable release.** Core requires Go 1.23+. No third-party core dependencies.

```bash
go get github.com/abdulsalamalkhatib96/laravel-go-settings@main
```

```go
type Payments struct {
    DepositEnabled bool `settings:"deposit_enabled"`
    Currency string `settings:"currency" required:"true"`
}

var payments = settings.Define("payments", Payments{true, "AED"})
manager := settings.New(memory.New())
if err := settings.Register(manager, payments); err != nil { return err }

snapshot, err := settings.Update(ctx, manager, payments,
    func(p *Payments) error { p.DepositEnabled = false; return nil },
    settings.WithScope(scope.Brand("brand-123")),
)
```

Imports: root package as settings, repository/memory, scope.

## Guarantees and boundaries

- Explicit typed registration; top-level exported fields require unique settings tags. Nested values use encoding/json and custom JSON marshalers.
- Defaults are cloned via serialization; absent groups read defaults without writes.
- Save uses a versioned snapshot, bound to the manager and namespace; stale saves fail. Update runs its callback once; retry only side-effect-free callbacks.
- Global, brand, tenant, user and custom scopes are independent. Authenticate and authorize scope selection in the application.
- Encrypted fields use AES-256-GCM with scope/group/field associated data, random nonces and key IDs. Supply keys from a trusted secret store. Saving with a new active key re-encrypts values; explicit bulk rotation and authenticated key usage inspection are available. Snapshot JSON and common log formatting expose metadata only; never log Snapshot.Value. Export omits secrets. See [encryption and rotation](docs/encryption.md).
- Locks are persistent record metadata and protected by CAS. Application authorization is mandatory for Lock and Unlock.
- Missing fields use defaults; removed fields are preserved by Save. Schema changes use the transactional [migration system](docs/migrations.md) on SQL or memory.
- Memory storage is for tests and development; SQL and Redis repositories are available for persistent storage. See [storage documentation](docs/storage.md). Optional [cache decorators](docs/cache.md) support memory and shared Redis, with explicit bounded-staleness or strong reads. Scope inheritance, durable audit and native Laravel Go provider/CLI are not yet complete.

## Checks

```bash
go test -race ./...
go vet ./...
```
See ROADMAP.md for remaining work. MIT licensed.
