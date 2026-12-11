# Transactional audit and non-secret restore

Wrap a transactional repository (SQL or memory; Redis alone is unsupported). Keep the audit decorator outermost so typed registration can validate the retention allowlist.

```go
repo, err := audit.New(sqlRepository, audit.Config{
    MaxEntries: 100,
    RetainFields: map[string][]string{"payments": {"deposit_enabled"}},
})
if err != nil { return err }
manager := settings.New(repo, settings.WithEncryption(encrypter))
// Register typed definitions before use.
ctx = audit.WithActor(ctx, authenticatedActorID)
```

Every write through the decorator journals metadata atomically on the same transaction. An ignored journal failure poisons the transaction. All writers must use the decorator; raw storage access bypasses auditing. Each application supplies a trusted actor and authorizes each scope. History is bounded per group by count and 2 MiB; export to an external tamper-resistant archive for compliance and long retention. No values are retained by default. Only explicitly allowlisted non-encrypted fields may be restored through the typed API. Do not retain sensitive fields merely because they are not tagged encrypted.

`settings.AuditHistory(ctx, manager, definition, beforeVersion, limit, options...)` returns metadata newest first. `settings.RestoreVersion(ctx, manager, definition, historicalVersion, expectedCurrentVersion, options...)` applies the retained patch to the current scope with normal validation, locking and CAS. It preserves current secrets and creates a new version; it does not rewind or resurrect deleted groups. A removed retention policy revokes access to the corresponding historical values. Delete entries have no snapshot.

The optional Notify callback runs after commit and is best-effort. Errors and panics do not turn a committed write into a failed one. Poll the durable journal for reconciliation; this is not an exactly-once event delivery system. Use an external durable outbox for guaranteed broker publication. Database migrations remain explicitly application-owned.
