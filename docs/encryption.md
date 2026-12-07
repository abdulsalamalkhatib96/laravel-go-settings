# Encryption and key rotation

Use AES-256-GCM with a random 96-bit nonce, 32-byte keys and an immutable key ID.
Associated data binds ciphertext to its scope, group and field. Key IDs are
metadata, not secret keys. Do not assign the same raw key to multiple IDs.
Keep keys in a trusted secret manager, never in source code or settings storage.

## Rolling rotation procedure

1. Generate a new independent 32-byte key using a cryptographically secure
   random generator. Deploy a combined keyring (old and new keys) to ALL readers
   and writers while the old key remains active.
2. Switch writers to the new active key using a new immutable keyring or
   WithActive. Stop old-key writers before retiring the key. A normal Save
   encrypts defined secret fields using the active key.
3. Run Rotate for every registered group and scope, or RotateBulk for an
   explicit list of scopes per group. These use authoritative reads and CAS.
   Each group commits atomically; the batch is deliberately resumable, not a
   global transaction. A missing group is skipped, not created.
4. Retry failed/conflicting targets and verify InspectKeyUsage for every known
   encrypted field and scope. It authenticates the data before reporting IDs.
   Include historical schemas, backups, migration data and offline writers in
   your inventory. Unknown fields are preserved, never guessed to be encrypted.
5. Retain old keys as long as backups or other encrypted copies require them.
   Invalidate or wait out caches containing old ciphertext. Remove old keys
   only after a complete inventory and successful restore verification.
   A missing key is a hard decryption failure; there is no fallback to defaults.

```go
keyring, err := encryption.New("2026_12", keysFromSecretManager)
if err != nil { return err }
m := settings.New(store, settings.WithEncryption(keyring))
if err := settings.Register(m, payments); err != nil { return err }
result, err := settings.Rotate(ctx, m, payments)
if err != nil { return err }
usage, err := settings.InspectKeyUsage(ctx, m, payments)
```

Rotation preserves plaintext bytes, locks, unknown fields and non-secret
fields. It never populates missing fields or changes defaults. Already-active
ciphertexts are authenticated and left untouched. An interrupted operation
with ambiguous write outcome must be reconciled by re-reading the source;
repeating rotation with the same active key is idempotent.

## Redaction

Snapshot JSON, fmt formatting and slog values now expose metadata only.
This intentionally changes the development-preview serialization behavior.
Use Export for explicitly requested non-secret fields. Definition and Keyring
formatters redact defaults/internal encryption state. Never log Snapshot.Value,
raw repository records, the input key map, or arbitrary validator/codec
outputs. These mechanisms are not a universal secret detector. Nested secrets
must be marked by encrypting their whole top-level setting.

The original kid/data envelope is retained for compatibility; key IDs identify
versions of keys, not a new ciphertext format. The key ID selects the AEAD;
authentication requires the correct distinct key and associated data.

No automatic key retirement, KMS provider, global scope enumeration, persistent
rotation job journal, or cross-process key rollout orchestration is supplied.
Applications own these operations. Bulk results are per attempted target;
cancellation stops scheduling further targets.
