# Contributing

Use gofmt, go vet ./..., and go test -race ./... before opening a PR.
Repository implementations must guarantee atomic version checks and isolate
mutable data. Include concurrency, cancellation and failure tests for new
storage adapters. Never add secrets to fixtures or logs.
