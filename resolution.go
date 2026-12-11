package settings

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
)

// Resolution is a read-only effective group. Source is the canonical scope
// key of the first persisted group, or empty when definition defaults apply.
// Snapshot is detached: it cannot be passed to Save, even at the source.
type Resolution[T any] struct {
	Snapshot  Snapshot[T]
	Source    string
	Persisted bool
}

// Resolve reads an explicit most-specific-to-least-specific scope chain.
// The first existing whole group wins; missing fields use definition defaults.
// No implicit global fallback, field merging, or cross-scope authorization is
// performed. The caller must authorize every scope in the chain. Reads are
// fresh but are not a multi-record transactional snapshot.
func Resolve[T any](ctx context.Context, m *Manager, d *Definition[T], chain ...scope.Scope) (Resolution[T], error) {
	var zero Resolution[T]
	if len(chain) == 0 || len(chain) > 32 {
		return zero, ErrUnknownScope
	}
	keys := make([]repository.GroupKey, 0, len(chain))
	seen := make(map[string]bool, len(chain))
	for _, candidate := range chain {
		k, err := key(ctx, m, d, []Option{WithScope(candidate)})
		if err != nil {
			return zero, err
		}
		if seen[k.Scope] {
			return zero, ErrUnknownScope
		}
		seen[k.Scope] = true
		keys = append(keys, k)
	}
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		record, err := repository.LoadFresh(ctx, m.repo, k)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return zero, err
		}
		s, err := snapshot(m, d, k, record)
		if err != nil {
			return zero, err
		}
		s.owner = nil
		return Resolution[T]{Snapshot: s, Source: k.Scope, Persisted: true}, nil
	}
	s, err := snapshot(m, d, keys[len(keys)-1], repository.Record{})
	if err != nil {
		return zero, err
	}
	s.owner = nil
	return Resolution[T]{Snapshot: s}, nil
}

// Import applies a nonempty patch of declared, non-encrypted setting fields
// to one explicit scope. Unknown/encrypted fields are rejected even when the
// definition normally preserves unknown storage fields. Existing values,
// encrypted fields, validation, locks and version checks are handled by Save.
// Import never retries a conflicting write or implicitly writes a parent scope.
func Import[T any](ctx context.Context, m *Manager, d *Definition[T], patch map[string]json.RawMessage, opts ...Option) (Snapshot[T], error) {
	var zero Snapshot[T]
	if _, err := key(ctx, m, d, opts); err != nil {
		return zero, err
	}
	if len(patch) == 0 || len(patch) > len(d.fields) {
		return zero, ErrInvalidValue
	}
	allowed := make(map[string]bool, len(d.fields))
	for _, f := range d.fields {
		allowed[f.name] = !f.encrypted
	}
	for name := range patch {
		if !allowed[name] {
			return zero, ErrInvalidValue
		}
	}
	s, err := Refresh(ctx, m, d, opts...)
	if err != nil {
		return zero, err
	}
	values, err := d.encode(s.Value)
	if err != nil {
		return zero, err
	}
	for name, value := range patch {
		values[name] = append(json.RawMessage(nil), value...)
	}
	s.Value, err = d.prepare(values)
	if err != nil {
		return zero, err
	}
	return Save(ctx, m, d, s, opts...)
}
