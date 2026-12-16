# Explicit scope inheritance and import

`Resolve(ctx, manager, definition, scope.User(userID), scope.Tenant(tenantID), scope.Global())` reads the first persisted **whole group** in that exact order. Validate the caller's entitlement to each scope before calling. There is no inferred hierarchy, implicit global access, per-field merge, or cross-scope transaction. A persisted group with zero or false values still wins. A missing group falls through; any operational, decryption or validation error stops resolution. The returned snapshot is detached and cannot be saved.

`Import(ctx, manager, definition, patch, settings.WithScope(scope.Tenant(tenantID)))` applies a nonempty map of JSON values to known non-secret fields. It refreshes the target group and uses ordinary validation, locks and compare-and-swap. Unknown and encrypted fields are rejected; existing secrets are retained. Treat the patch as untrusted input and authorize the target scope and editable settings in the application. Do not blindly retry conflicts.

## Explicit field resolution

```go
view, sources, err := settings.ResolveFields(ctx, manager, definition,
    settings.FieldLayer{Scope: scope.Tenant(tenantID), Fields: []string{"active"}},
    settings.FieldLayer{Scope: scope.Global(), Fields: []string{"active", "country"}},
)
```

Authorize every layer before calling. The first persisted selected field wins, including explicit zero, false and null. The result is detached and validated as a whole. Sources maps persisted field names to their scope keys. Unselected fields retain definition defaults. This operation rejects groups with encrypted fields, duplicate scopes and unknown names. It does not provide a transactional snapshot. Save stores a full group, so keep the field selection policy in application code.

## Reserved namespace migration

On main, Custom rejects the exact built-in names global, tenant, user and
brand. Check Custom calls before upgrading. Previously these aliases could
share a storage key with a built-in scope. Use the corresponding built-in
constructor when sharing was intentional. Otherwise verify ownership before
moving data to a distinct name. Decode and re-encrypt encrypted fields for
the new scope using the application, since their authentication binds the key.

The first field lock on an absent group now creates the validated defaults,
encrypted fields and lock in a single write. Concurrent initialization can
return a version conflict. Reload and decide whether the change is still valid.
