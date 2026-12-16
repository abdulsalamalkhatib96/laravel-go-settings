# Storage repositories

The root module remains dependency-free. SQL accepts an application-owned
*sql.DB; Redis accepts an adapter function so the application can reuse its own
client, connection pool and TLS configuration. The integration module contains
concrete examples and pinned database client versions.

## SQL

```go
db, err := sql.Open("pgx", dsn) // import pgx/stdlib or your chosen driver
if err != nil { return err }
store, err := sqlstore.New(db, sqlstore.PostgreSQL)
if err != nil { return err }
if err := store.Migrate(ctx); err != nil { return err } // deployment step
manager := settings.New(store)
```

Supported dialects: MySQL, PostgreSQL and SQLite. MariaDB requires separate
compatibility verification. Configure connection limits and timeouts in the host
application. Migrate creates settings_groups if absent; it is not a schema
upgrade framework. Version and tombstone are SQL columns; values, lock metadata
and timestamps are serialized together. Schema version and migration history
are intentionally deferred to the migration system. Logical scope and group
identity are retained, and the primary key hashes the canonical tuple to avoid
collation-dependent equality and long indexes. Never manually purge tombstones
while stale snapshots may exist.

## Redis

```go
client := redis.NewClient(&redis.Options{Addr: addr, MaxRetries: -1})
store, err := redisstore.New(func(ctx context.Context, script string,
    keys []string, args ...any) (any, error) {
    return client.Eval(ctx, script, keys, args...).Result()
}, "myapp:settings")
if err != nil { return err }
manager := settings.New(store)
```

Use a dedicated namespace and persistent Redis instance. Enable AOF and
appropriate fsync, backups, noeviction and TLS/ACLs. Do not attach TTLs to
repository keys. Lua atomically checks the decimal-string version and updates
the single hash, including tombstones. Redis failover or restoration can lose
acknowledged writes and version history depending on replication and durability
configuration. Do not reuse stale snapshots after restoring backups. SQL is
preferred for authoritative business-critical settings.

## Concurrency and failures

Create and CAS return ErrVersionConflict when another writer wins.
Repository errors propagate; do not interpret connection failure as absence.
A timeout or lost response during a mutation can have an ambiguous outcome;
reload and reconcile rather than blindly retrying a side-effectful update.
The contract suite tests lifecycle, metadata, version monotonicity, isolation,
cancellation, and concurrent create/CAS.

Run root tests: go test -race ./...
Run real storage tests: cd integration && go test -mod=mod -race -v ./...
Set SETTINGS_TEST_MYSQL, SETTINGS_TEST_POSTGRES and SETTINGS_TEST_REDIS to
dedicated disposable services; SQL tests delete rows in settings_groups.
Never point these tests at a production database.

## Workload verification

CI runs TestMixedProfile against dedicated SQLite, MySQL, PostgreSQL and
Redis instances. The profile uses 32 tenant keys and eight workers. It
issues 1,800 reads and 200 read/compare-and-swap attempts. Alternate
updates target the same hot key. A stale writer must return a version
conflict. Every final revision must equal the number of acknowledged
updates for its tenant. A timing sample includes both load and update for
writes, including conflicts. The race detector is enabled in CI.

To reproduce locally, run the following from the integration module with
only disposable services configured. SQLite runs in a temporary directory.
The other backends use SETTINGS_TEST_MYSQL, SETTINGS_TEST_POSTGRES and
SETTINGS_TEST_REDIS. Unconfigured backends skip.

```sh
SETTINGS_MIXED_PROFILE=1 go test -race -count=3 -v -run '^TestMixedProfile$' .
```

This profile tests consistency under contention. Before deployment, compare
the observed distribution with the target payload sizes, connection pools,
read/write mix, network latency and cache policy. CI timings are not an SLA.
