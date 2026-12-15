# Laravel Go Settings

> **Compatibility on main** — The Laravel integration now targets `go.laravel.com v0.3.0`. Use Go 1.27.5 or a newer patched toolchain for verification. The versioned installation instructions below refer to the previous tag on Laravel Go v0.2.0. Pin a reviewed commit to use the new baseline.


Strongly typed, runtime-editable settings for Go applications. Independent of the web framework.

**v0.9.0 — Public beta, not a stable release.** Core requires Go 1.23+. No third-party core dependencies.

```bash
go get github.com/abdulsalamalkhatib96/laravel-go-settings@v0.9.0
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

For native Laravel Go integration:

```sh
go get github.com/abdulsalamalkhatib96/laravel-go-settings/laravel@v0.9.0
```

## Guarantees and boundaries

- Explicit typed registration; top-level exported fields require unique settings tags. Nested values use native JSON interfaces. Optional typed codecs, duration/timezone/enum helpers, automatic Validate methods and named cross-field rules are available. See [types and validation](docs/types-and-validation.md) and the [runnable example](examples/advanced/main.go).
- Defaults are cloned via serialization; absent groups read defaults without writes.
- Save uses a versioned snapshot, bound to the manager and namespace; stale saves fail. Update runs its callback once; retry only side-effect-free callbacks.
- Global, brand, tenant, user and custom scopes are independent. Authenticate and authorize scope selection in the application.
- Encrypted fields use AES-256-GCM with scope/group/field associated data, random nonces and key IDs. Supply keys from a trusted secret store. Saving with a new active key re-encrypts values; explicit bulk rotation and authenticated key usage inspection are available. Snapshot JSON and common log formatting expose metadata only; never log Snapshot.Value. Export omits secrets. See [encryption and rotation](docs/encryption.md).
- Locks are persistent record metadata and protected by CAS. Application authorization is mandatory for Lock and Unlock.
- Missing fields use defaults; false, zero, empty and nullable values keep their meaning. Unknown top-level fields are preserved by Save by default; strict schema policies are opt-in. Malformed JSON and unsupported native types fail explicitly. Schema changes use the transactional [migration system](docs/migrations.md) on SQL or memory.
- Defaults, reads and write candidates are validated. Save validates the decoded wire representation before the repository write and does not call application codecs or validators after a successful commit. Structured errors contain declared field/rule identifiers and never arbitrary callback messages.
- Memory storage is for tests and development; SQL and Redis repositories are available for persistent storage. See [storage documentation](docs/storage.md). Optional [cache decorators](docs/cache.md) support memory and shared Redis, with explicit bounded-staleness or strong reads. Explicit whole-group scope resolution and non-secret import are available; see [scope resolution](docs/scope-resolution.md). A native Laravel Go service provider and metadata-only list command are available in the [Laravel adapter](docs/laravel.md). Opt-in transactional [audit history and non-secret restore](docs/audit.md) support SQL/memory, bounded history, best-effort post-commit notifications and an optional [durable metadata outbox](docs/outbox.md). The native adapter also supports explicitly authorized history and restore commands. On main, ResolveFields supports explicit non-secret field inheritance and PendingTargets discovers outboxes for trusted workers.

## Checks

```bash
go test -race ./...
go vet ./...
```
See ROADMAP.md for remaining work. MIT licensed.
