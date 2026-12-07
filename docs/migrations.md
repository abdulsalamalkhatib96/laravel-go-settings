# Settings migrations

Use a transactional repository (SQL or memory). Redis repository intentionally
does not implement this capability: arbitrary multi-key transactions cannot be
made safe across Redis Cluster slots by composing independent Lua writes.

Register immutable migrations in ascending version order (registration order
does not matter); use a deployment command or startup job to invoke the runner.
All pending migrations in an Up/UpTo call, or all selected Down callbacks in a
Rollback call, and their history are committed in one transaction. SQL uses
serializable isolation; conflicting processes can receive a serialization,
deadlock or busy error. Re-run the entire migration after reconciling the
outcome. Memory serializes all access for development. Callbacks must use only
the provided Editor, never access the root store or external services, and
must not ignore operation errors. Do not run DDL through these migrations.
Schedule schema changes with application deployment; old application versions
may still write old setting names after a migration.

```go
reg := migration.NewRegistry()
ref := migration.Ref{Scope: scope.Global(), Group: "payments"}
field := migration.Field{Ref: ref, Name: "currency"}
plain := migration.Plain{}
err := reg.Register(migration.Migration{
    Version: 1, Name: "create_payments",
    Up: func(ctx context.Context, e *migration.Editor) error {
        if err := e.CreateGroup(ctx, ref); err != nil { return err }
        return e.Add(ctx, field, json.RawMessage(`"AED"`), plain)
    },
    Down: func(ctx context.Context, e *migration.Editor) error {
        return e.DropGroup(ctx, ref)
    },
})
if err != nil { return err }
runner, err := migration.NewRunner(store, reg)
if err != nil { return err }
if err = runner.Up(ctx); err != nil { return err }
```

- Status exposes applied and pending migrations; journal versions are the schema
  version of this repository. UpTo is inclusive. Rollback reverses a requested
  count, newest first; a missing Down function rejects the entire rollback.
- Add/Delete/Transform/Move/Copy/Rename operate on explicit scope and field
  references. CreateGroup/DropGroup/RenameGroup support group lifecycle.
  Destination conflicts and locks fail closed. No overwrite by default.
- Each operation requiring value decoding/encoding requires an explicit codec.
  Use Plain only for unencrypted settings, Encrypted for encrypted settings
  with the original keyring. Renames/moves rebind AES-GCM associated data.
  RenameGroup requires a codec for each stored field. Custom codecs and
  transforms are responsible for their own validation and safe error messages.
  Never pass Plain for an encrypted field or log plaintext.
- Down is author-defined, not inferred; deleting data or changing values can
  be irreversible. Take backups and supply tested reverse callbacks when
  possible. An inverse operation cannot reconstruct arbitrary deleted data.
- Registry history compares immutable versions and names, not callback source
  code. Never edit applied migrations. History is stored in a reserved scope
  in the same repository; back it up together with the settings groups.
- Migrations intentionally operate on stored values, not typed defaults.
  Update the application definitions to match the new schema before use.
- No Redis migration support, automatic scope enumeration, CLI, or persistent
  audit trail beyond applied migration history in this milestone.
