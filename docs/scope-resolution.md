# Explicit scope inheritance and import

`Resolve(ctx, manager, definition, scope.User(userID), scope.Tenant(tenantID), scope.Global())` reads the first persisted **whole group** in that exact order. Validate the caller's entitlement to each scope before calling. There is no inferred hierarchy, implicit global access, per-field merge, or cross-scope transaction. A persisted group with zero or false values still wins. A missing group falls through; any operational, decryption or validation error stops resolution. The returned snapshot is detached and cannot be saved.

`Import(ctx, manager, definition, patch, settings.WithScope(scope.Tenant(tenantID)))` applies a nonempty map of JSON values to known non-secret fields. It refreshes the target group and uses ordinary validation, locks and compare-and-swap. Unknown and encrypted fields are rejected; existing secrets are retained. Treat the patch as untrusted input and authorize the target scope and editable settings in the application. Do not blindly retry conflicts.

The framework provider, CLI, durable audit/restore and field-level inheritance are not supplied by this change.
