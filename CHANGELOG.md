# Changelog

## v0.10.0-beta.1 — Beta

Concurrent writes in a shared transaction preserve committed notifications. Initial creation with a lock is atomic. Outbox discovery rejects malformed records. The core and Laravel adapter include compatibility checks and mixed read/write tests on four stores.

The core supports Go 1.23+. Move custom scopes out of reserved namespaces before upgrading. Pin both modules to this beta. Independent security review and workload validation for the target deployment remain open.

## v0.9.0 — First public beta

Typed settings for Go, with versioned compare-and-swap, SQL/Redis/memory storage, scopes, explicit whole-group inheritance, migrations, caching, encryption and key rotation, non-secret imports and restore, atomic audit history and optional durable metadata outbox. The separate Laravel Go adapter provides application-scoped registration and authorized CLI commands.

Install the core and, optionally, the Laravel adapter:

```sh
go get github.com/abdulsalamalkhatib96/laravel-go-settings@v0.9.0
go get github.com/abdulsalamalkhatib96/laravel-go-settings/laravel@v0.9.0
```

The core remains dependency-free and supports Go 1.23+. The adapter targets Laravel Go v0.2.0 (Go 1.27, CI 1.27.5). Both module tags refer to the same tested release commit. The transactional audit and outbox require SQL or memory, not Redis alone. Whole-group inheritance is explicit; field-level merging and global outbox enumeration are outside this release. This public beta is not a stable API, a tamper-proof compliance archive, or independent production/security certification.
