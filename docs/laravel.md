# Native Laravel Go integration (public beta)

The core remains framework-independent (Go 1.23+). On main, the `laravel/` module targets Laravel Go v0.3.0 and Go 1.27.5 for CI. The published beta targets Laravel Go v0.2.0. Install the versioned adapter with `go get github.com/abdulsalamalkhatib96/laravel-go-settings/laravel@v0.9.0`. It requires the matching core v0.9.0. The local replace directive is only for development in a source checkout; downstream applications resolve the tagged root module.

```go
import (
    settings "github.com/abdulsalamalkhatib96/laravel-go-settings"
    adapter "github.com/abdulsalamalkhatib96/laravel-go-settings/laravel"
    framework "go.laravel.com"
)

pkg, err := adapter.New(manager, adapter.Options{EnableCommands: true})
if err != nil { return err }
// Append pkg to framework.Options.Packages.
_ = []framework.Package{pkg}
```

Register all definitions with the application-owned manager before boot. Resolve the manager inside request/job contexts with `adapter.From(ctx)` and use the typed root functions normally. Use a distinct manager per application. The framework package does not open or close caller-owned SQL/Redis connections, run migrations, or authorize scope selection. Existing repository adapters and explicit scope resolution remain available.

Optional `settings:list` lists only registered group names; it never exports values, changes records, or accepts scope IDs. Keep command access restricted to trusted operators. The separate history and restore commands require explicit audit bindings and authorization. See [audit outbox](outbox.md).

Run the native tests from the checkout:

```sh
cd laravel
go mod verify
go test -mod=readonly -race ./...
go vet -mod=readonly ./...
```
