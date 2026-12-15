# Roadmap

- v0.1: typed core, registry, memory storage, isolation and optimistic locking; native service provider implemented in the development adapter.
- v0.2: SQL (MySQL, PostgreSQL, SQLite) and Redis adapters, reusable contract tests, real-service CI matrix and operational documentation implemented; MariaDB compatibility, production verification remains.
- v0.3: migration registry, durable history on SQL, explicit codecs, atomic up/down and group/field operations on transactional SQL/memory; Redis transactions and native CLI remain unsupported.
- v0.4: optional memory/Redis read-through cache, reservation fencing, TTL, explicit strong reads, transaction-aware invalidation and local miss coalescing; cross-process singleflight is not provided.
- v0.5: immutable active-key switching, authenticated key inspection, atomic per-group rewrap, explicit-scope resumable bulk rotation, metadata-only snapshot serialization and security tests implemented; global inventory and key lifecycle orchestration remain application responsibilities.
- v0.6: immutable typed codec bindings, opt-in duration/timezone/enum codecs, decimal/UUID text-adapter examples, native nested JSON interfaces, explicit null/zero/default semantics, strict schema options, automatic Validate methods, named rules, safe structured errors and pre-write wire validation implemented. Codecs apply to whole top-level settings; nested custom values use native JSON methods. No third-party arithmetic dependencies or automatic recursive codec dispatch.
- v0.7: isolated namespaces and explicit whole-group scope resolution implemented; native manager resolution available through the development adapter.
- v0.8: non-secret patch import implemented; metadata-only list command implemented; opt-in transactional metadata audit, retained non-secret restore and post-commit notifications implemented; bounded durable metadata outbox and authorized history/restore commands implemented; paged SQL and memory outbox discovery implemented on main. Production verification remains.
- v0.9: public beta release with versioned core and native adapter; independent security review, representative benchmarks and API freeze remain.
- v1.0: tagged stable release only after the above gates pass.
