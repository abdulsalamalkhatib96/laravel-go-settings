# ![Laravel Go Settings • Typed runtime configuration](https://raw.githubusercontent.com/abdulsalamalkhatib96/abdulsalamalkhatib96/main/banners/settings.png)

[![Tagged v0.10.0-beta.1](https://img.shields.io/badge/tag-v0.10.0--beta.1-096879?style=flat-square)](https://github.com/abdulsalamalkhatib96/laravel-go-settings/tree/v0.10.0-beta.1)
[![CI on main](https://github.com/abdulsalamalkhatib96/laravel-go-settings/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/abdulsalamalkhatib96/laravel-go-settings/actions/workflows/ci.yml)
[![License MIT](https://img.shields.io/badge/license-MIT-14324c?style=flat-square)](LICENSE)

[Example](#quick-start) · [All 14 packages](https://github.com/abdulsalamalkhatib96/abdulsalamalkhatib96/blob/main/PACKAGES.md) · [Releases](https://github.com/abdulsalamalkhatib96/laravel-go-settings/releases) · [Issues](https://github.com/abdulsalamalkhatib96/laravel-go-settings/issues)

| Tagged version | Go module | Laravel Go target | Status |
| --- | --- | --- | --- |
| [v0.10.0-beta.1](https://github.com/abdulsalamalkhatib96/laravel-go-settings/tree/v0.10.0-beta.1) | 1.23.0+ | v0.3.0 · separate module | Public beta |

> **v0.10.0-beta.1** targets Laravel Go v0.3.0. The previous v0.9.0 beta targets v0.2.0. Review the [upgrade notes](docs/current-release.md) before changing versions.

Strongly typed, runtime-editable settings for Go applications. Independent of the web framework.

**v0.10.0-beta.1 — Evaluation release.** Core requires Go 1.23+. No third-party core dependencies.

## Quick start

```bash
go get github.com/abdulsalamalkhatib96/laravel-go-settings@v0.10.0-beta.1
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
go get github.com/abdulsalamalkhatib96/laravel-go-settings/laravel@v0.10.0-beta.1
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
