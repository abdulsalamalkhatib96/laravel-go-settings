# Settings v0.10.0-beta.1

**Beta for evaluation.** The Laravel Go integration targets `go.laravel.com v0.3.0`. Verification uses Go 1.27.5.

Concurrent writes in a shared transaction preserve committed notifications. Initial creation with a lock is atomic. Outbox discovery rejects malformed records. The core and Laravel adapter include compatibility checks and mixed read/write tests on four stores.

## Installation

```sh
go get github.com/abdulsalamalkhatib96/laravel-go-settings@v0.10.0-beta.1
go get github.com/abdulsalamalkhatib96/laravel-go-settings/laravel@v0.10.0-beta.1
```

## Before upgrading

The core supports Go 1.23+. Move custom scopes out of reserved namespaces before upgrading. Pin both modules to this beta. Independent security review and workload validation for the target deployment remain open.

The previous v0.9.0 beta targets Laravel Go v0.2.0. Select the exact version when testing this prerelease.
