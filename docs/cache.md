# Optional settings cache

Wrap the repository, not decoded typed settings. Encrypted fields remain
ciphertext in the cache; unencrypted values still require access controls.

```go
backend, err := cache.NewMemory(1024)
if err != nil { return err }
cfg := cache.DefaultConfig()
cfg.TTL = 15 * time.Second
cached, err := cache.New(store, backend, cfg)
if err != nil { return err }
manager := settings.New(cached)
```

For shared Redis, use cache.NewRedis with the same EvalFunc adapter shown in
docs/storage.md, but a separate cache prefix. Configure Redis authentication,
TLS, eviction and timeouts. All cache instances for one source must share the
same prefix, backend, and TTL policy. Do not reuse prefixes between databases.

## Consistency

BoundedStaleness is opt-in when a decorator is installed. TTL begins when a
miss reservation is created, not when a slow database read finishes. A fill
must match the reservation identity and may not replace a newer cached version.
Invalidation deletes the reservation and prevents old in-flight reads from
repopulating it. The cache is best-effort; concurrent readers can still return
an earlier snapshot before invalidation completes. If a writer bypasses the
decorator, a process crashes after committing, or invalidation fails, a cached
value can remain until its reservation expires. Local memory caches do not
coordinate across processes. Use a shared Redis backend or Strong mode.

Strong mode bypasses cache reads and delegates consistency to the underlying
database/repository. settings.Refresh, Save's validation read, Exists, and
Lock/Unlock use the authoritative repository. CAS always executes at the
source. Use strong reads for authorization, payment decisions and other
operations that cannot tolerate stale configuration; application-level atomic
business decisions may still require their own transactions.

Missing groups and source errors are not cached. Backend failures fall back
to the source, writes never retry because of cache failure, and invalidation
runs with an independent bounded context after writes, including uncertain
outcomes. The OnError callback receives operation names, never raw errors
or values. The cache backend must honor cancellation for timeout guarantees.
Concurrent same-key misses coalesce per process; distributed singleflight
across processes is intentionally not implemented. Use TTL jitter at the
application level if many groups expire simultaneously.

Use cache.NewTransactional with a transactional source for migration runners.
Transactional reads bypass the cache and touched keys are invalidated after
commit or rollback. Do not run migrations via an uncached source if immediate
invalidation is required. Never share a cache across incompatible schemas
or restored databases; change the namespace after restore or flush it safely.
