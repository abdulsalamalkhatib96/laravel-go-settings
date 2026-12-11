# Durable settings event delivery

Set audit.Config.OutboxCapacity to 1..1000 to enqueue one metadata-only event for every successful audited mutation on the same transaction. The outbox is separate from bounded audit history: history eviction cannot delete pending events. A full outbox rejects the entire mutation, rather than losing events. Capacity is per scope/group with a 2 MiB byte bound. Zero disables new events but existing events can still be drained.

A trusted worker explicitly enumerates authorized repository.GroupKey targets and calls PendingEvents or PublishPending. Use a real broker confirmation or application acknowledgement before MarkDelivered. IDs are stable for each scope/group/version. Concurrent workers, crashes, or ambiguous acknowledgements can redeliver; deduplicate by ID. This is at-least-once, not an exactly-once publisher or a global queue enumerator. It requires the same transactional storage as audit; Redis-only storage is not sufficient.

The separate native adapter optionally exposes settings:history and settings:restore for BindAuditGroup definitions. Options.AuthorizeAudit must authenticate and authorize each exact operation, group and scope and return a trusted actor. Scope is explicit, for example:

```sh
settings:history payments --scope=global --limit=20
settings:restore payments 4 --scope=tenant --id=tenant-a --expected=7 --confirm
```

Invoke through your Laravel application's command runner. Restore writes a new version using existing validation, retained non-secret fields, locks and CAS. No settings values are printed. No arbitrary write command or secret import is exposed.
