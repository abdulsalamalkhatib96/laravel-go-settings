package settings

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
)

// FieldLayer is an authorized scope and an explicit set of non-secret fields
// allowed to participate in inheritance. Save stores whole groups, so this
// selection is necessary to distinguish a stored default from an override.
type FieldLayer struct {
	Scope  scope.Scope
	Fields []string
}

// ResolveFields applies the most specific persisted value for each selected
// field. Missing fields use the next layer or the definition default. The
// returned snapshot has no owner or writable version. Secret-bearing groups
// are excluded to prevent cross-scope credential inheritance.
func ResolveFields[T any](ctx context.Context, m *Manager, d *Definition[T], layers ...FieldLayer) (Snapshot[T], map[string]string, error) {
	var zero Snapshot[T]
	if len(layers) == 0 || len(layers) > 32 {
		return zero, nil, ErrUnknownScope
	}
	keys := make([]repository.GroupKey, len(layers))
	seen := make(map[string]bool)
	for i, l := range layers {
		k, e := key(ctx, m, d, []Option{WithScope(l.Scope)})
		if e != nil {
			return zero, nil, e
		}
		if seen[k.Scope] {
			return zero, nil, ErrUnknownScope
		}
		keys[i] = k
		seen[k.Scope] = true
	}
	allowed := map[string]bool{}
	for _, f := range d.fields {
		if f.encrypted {
			return zero, nil, ErrInvalidValue
		}
		allowed[f.name] = true
	}
	for _, l := range layers {
		if len(l.Fields) == 0 || len(l.Fields) > len(allowed) {
			return zero, nil, ErrInvalidValue
		}
		used := map[string]bool{}
		for _, name := range l.Fields {
			if !allowed[name] || used[name] {
				return zero, nil, ErrInvalidValue
			}
			used[name] = true
		}
	}
	values := map[string]json.RawMessage{}
	sources := map[string]string{}
	for i, k := range keys {
		if e := ctx.Err(); e != nil {
			return zero, nil, e
		}
		rec, e := repository.LoadFresh(ctx, m.repo, k)
		if errors.Is(e, ErrNotFound) {
			continue
		}
		if e != nil {
			return zero, nil, e
		}
		if _, e = d.decode(rec.Values); e != nil {
			return zero, nil, e
		}
		for _, name := range layers[i].Fields {
			if raw, ok := rec.Values[name]; ok {
				if _, taken := values[name]; !taken {
					values[name] = raw
					sources[name] = k.Scope
				}
			}
		}
	}
	v, e := d.prepare(values)
	if e != nil {
		return zero, nil, e
	}
	return Snapshot[T]{Value: v}, sources, nil
}
