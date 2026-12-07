# Roadmap

- v0.1: typed core, registry, memory storage, isolation and optimistic locking; native framework provider remains.
- v0.2: SQL (MySQL, PostgreSQL, SQLite) and Redis adapters, reusable contract tests, real-service CI matrix and operational documentation implemented; MariaDB compatibility, native Laravel Go wiring and release verification remain.
- v0.3: migration registry, durable history on SQL, explicit codecs, atomic up/down and group/field operations on transactional SQL/memory; Redis transactions and native CLI remain unsupported.
- v0.4: optional memory/Redis read-through cache, reservation fencing, TTL, explicit strong reads, transaction-aware invalidation and local miss coalescing; cross-process singleflight is not provided.
- v0.5: immutable active-key switching, authenticated key inspection, atomic per-group rewrap, explicit-scope resumable bulk rotation, metadata-only snapshot serialization and security tests implemented; global inventory and key lifecycle orchestration remain application responsibilities.
- v0.6: nested JSON and validators implemented; extend codec registry and validation.
- v0.7: isolated namespaces implemented; add explicit inheritance and resolver integration.
- v0.8: durable audit, events, restore, import and CLI.
- v0.9: integration matrix, security review, benchmarks, API freeze.
- v1.0: tagged stable release only after the above gates pass.
