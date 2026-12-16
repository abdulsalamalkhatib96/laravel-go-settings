# Contributing

Use gofmt, go vet ./..., and go test -race ./... before opening a PR.
Repository implementations must guarantee atomic version checks and isolate
mutable data. Include concurrency, cancellation and failure tests for new
storage adapters. Never add secrets to fixtures or logs.

## Candidate API freeze

The core and Laravel modules use commit
18512ea41f6bd9b89de4ba0ef3f23a0d1cddb623 as their public API baseline.
CI rejects incompatible exported Go signatures and prints additions for
review. The tool version is pinned in the api job. Run
`bash scripts/check-api.sh /path/to/baseline` with two separate checkouts.
Do not move the baseline to silence a failure. Review changes to behavior,
serialized values, scope identity, errors and storage formats separately.
