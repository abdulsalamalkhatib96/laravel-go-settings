# Durable settings event delivery

Set audit.Config.OutboxCapacity to 1..1000 to enqueue one metadata-only event for every successful audited mutation on the same transaction. The outbox is separate from bounded audit history: history eviction cannot delete pending events. A full outbox rejects the entire mutation, rather than losing events. Capacity is per scope/group with a 2 MiB byte bound. Zero disables new events but existing events can still be drained.

A trusted worker explicitly enumerates authorized repository.GroupKey targets and calls PendingEvents or PublishPending. Use a real broker confirmation or application acknowledgement before MarkDelivered. IDs are stable for each scope/group/version. Concurrent workers, crashes, or ambiguous acknowledgements can redeliver; deduplicate by ID. This is at-least-once, not an exactly-once publisher or a global queue enumerator. It requires the same transactional storage as audit; Redis-only storage is not sufficient.

The separate native adapter optionally exposes settings:history and settings:restore for BindAuditGroup definitions. Options.AuthorizeAudit must authenticate and authorize each exact operation, group and scope and return a trusted actor. Scope is explicit, for example:

```sh
settings:history payments --scope=global --limit=20
settings:restore payments 4 --scope=tenant --id=tenant-a --expected=7 --confirm
```

Invoke through your Laravel application's command runner. Restore writes a new version using existing validation, retained non-secret fields, locks and CAS. No settings values are printed. No arbitrary write command or secret import is exposed.

## Discovering targets on main

A trusted cross-tenant worker may use `targets, next, err := repo.PendingTargets(ctx, cursor, 25)` on SQL and memory stores. Start with an empty cursor. Process only authorized targets with PublishPending. Advance after successful processing, including empty pages, until next is empty. Start a new pass to catch concurrent inserts. The limit (1–100) counts scanned outboxes, including drained ones. SQL streams each page in one query. For large deployments add an index on (scope_key, deleted, group_name) through the application migration process. Never expose these identifiers through a tenant endpoint. Delivery remains at least once.

## Historical SQLite discovery measurement before full event validation

Reproduce in the integration module with `go test -run '^$' -bench BenchmarkDiscoverSQLite -benchtime=1s -benchmem -count=3 .`. On Linux amd64, Go 1.27.5, GOMAXPROCS=3, a local SQLite file with 100 tenants and one pending event per tenant took 0.821–0.872 ms per page of 100 targets across three samples. Each operation allocated about 283 kB. The benchmark includes indexed discovery and metadata decoding. It excludes writes, broker delivery, network latency and concurrent writers. Remeasure with representative payloads, drained queues and the deployed SQL engine.

## Page integrity and SQL load

Discovery validates event IDs, strictly increasing versions, group, scope
and nonzero event timestamps with the same decoder used by PendingEvents.
A corrupt record fails the entire page with ErrCorrupt and no cursor.
Investigate the stored data and retry from the last successful cursor.
These consistency checks do not authenticate the storage service.

In the integration module, use only disposable databases for
`SETTINGS_DISCOVERY_PROFILE=1 go test -race -v -count=1 -run '^TestDiscoveryProfile$' .`.
The test writes 300 synthetic groups per configured engine, drains 100,
and verifies the exact remaining set through ten full cursor scans.
CI exercises SQLite, MySQL and PostgreSQL with the default schema. The
reported p95 includes short or empty final pages and any existing test
outboxes. It excludes setup, concurrent writers and delivery.

When the audit decorator wraps a transactional cache, VisitScope reads
directly from the underlying SQL or memory store. Existing stored rows must
have an events array. Missing or null arrays are corrupt. A drained outbox
contains an empty array. During upgrades investigate any malformed records
against the delivery log before attempting repair.
