package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

func aad(k repository.GroupKey, name string) []byte {
	b, _ := json.Marshal([]string{"settings/v1", k.Scope, k.Group, name})
	return b
}
func plaintext[T any](m *Manager, d *Definition[T], k repository.GroupKey, r repository.Record) (map[string]json.RawMessage, error) {
	values := r.Clone().Values
	for _, f := range d.fields {
		b, exists := values[f.name]
		if exists && f.encrypted {
			p, err := m.encrypter.Open(b, aad(k, f.name))
			if err != nil {
				return nil, ErrEncryptionFailed
			}
			values[f.name] = p
		}
	}
	return values, nil
}
func snapshot[T any](m *Manager, d *Definition[T], k repository.GroupKey, r repository.Record) (Snapshot[T], error) {
	values, err := plaintext(m, d, k, r)
	if err != nil {
		return Snapshot[T]{}, err
	}
	v, err := d.prepare(values)
	if err != nil {
		return Snapshot[T]{}, err
	}
	return Snapshot[T]{Value: v, Version: r.Version, UpdatedAt: r.UpdatedAt, owner: m, key: k, version: r.Version}, nil
}
func Load[T any](ctx context.Context, m *Manager, d *Definition[T], opts ...Option) (Snapshot[T], error) {
	k, err := key(ctx, m, d, opts)
	if err != nil {
		return Snapshot[T]{}, err
	}
	r, err := m.repo.Load(ctx, k)
	if errors.Is(err, ErrNotFound) {
		r = repository.Record{}
	} else if err != nil {
		return Snapshot[T]{}, err
	}
	return snapshot(m, d, k, r)
}
func Refresh[T any](ctx context.Context, m *Manager, d *Definition[T], opts ...Option) (Snapshot[T], error) {
	k, err := key(ctx, m, d, opts)
	if err != nil {
		return Snapshot[T]{}, err
	}
	r, err := repository.LoadFresh(ctx, m.repo, k)
	if errors.Is(err, ErrNotFound) {
		r = repository.Record{}
	} else if err != nil {
		return Snapshot[T]{}, err
	}
	return snapshot(m, d, k, r)
}
func Save[T any](ctx context.Context, m *Manager, d *Definition[T], s Snapshot[T], opts ...Option) (Snapshot[T], error) {
	k, err := key(ctx, m, d, opts)
	if err != nil {
		return Snapshot[T]{}, err
	}
	return saveAt(ctx, m, d, s, k, "")
}

// saveAt keeps encryption, validation and an optional initial field lock in
// the same write. initialLock is only provided for a new snapshot.
func saveAt[T any](ctx context.Context, m *Manager, d *Definition[T], s Snapshot[T], k repository.GroupKey, initialLock string) (Snapshot[T], error) {
	if s.owner != m || s.key != k || s.Version != s.version {
		return Snapshot[T]{}, ErrInvalidSnapshot
	}
	values, err := d.encode(s.Value)
	if err != nil {
		return Snapshot[T]{}, err
	}
	candidate, err := d.prepare(values)
	if err != nil {
		return Snapshot[T]{}, err
	}
	old, err := repository.LoadFresh(ctx, m.repo, k)
	if errors.Is(err, ErrNotFound) && s.version == 0 {
		old = repository.Record{}
	} else if errors.Is(err, ErrNotFound) {
		return Snapshot[T]{}, ErrVersionConflict
	} else if err != nil {
		return Snapshot[T]{}, err
	}
	if old.Version != s.version {
		return Snapshot[T]{}, ErrVersionConflict
	}
	p, err := plaintext(m, d, k, old)
	if err != nil {
		return Snapshot[T]{}, err
	}
	oldValue, err := d.decode(p)
	if err != nil {
		return Snapshot[T]{}, err
	}
	oldEncoded, err := d.encode(oldValue)
	if err != nil {
		return Snapshot[T]{}, err
	}
	next := old.Clone()
	for _, f := range d.fields {
		b := values[f.name]
		if old.Locked[f.name] && !bytes.Equal(b, oldEncoded[f.name]) {
			return Snapshot[T]{}, fmt.Errorf("%w: %s", ErrLockedSetting, f.name)
		}
		if f.encrypted {
			sealed, e := m.encrypter.Seal(b, aad(k, f.name))
			if e != nil {
				return Snapshot[T]{}, ErrEncryptionFailed
			}
			b = sealed
		}
		next.Values[f.name] = b
	}
	if s.version == 0 {
		if initialLock != "" {
			next.Locked[initialLock] = true
		}
		next, err = m.repo.Create(ctx, k, next)
	} else {
		next, err = m.repo.CompareAndSwap(ctx, k, s.version, next)
	}
	if err != nil {
		return Snapshot[T]{}, err
	}
	// All application codecs and validators ran before the atomic write. A
	// successful commit cannot be turned into a local decode/validation error.
	return Snapshot[T]{Value: candidate, Version: next.Version, UpdatedAt: next.UpdatedAt, owner: m, key: k, version: next.Version}, nil
}

// Update invokes fn once. Callers decide whether retrying a conflict is safe.
func Update[T any](ctx context.Context, m *Manager, d *Definition[T], fn func(*T) error, opts ...Option) (Snapshot[T], error) {
	s, err := Load(ctx, m, d, opts...)
	if err != nil {
		return s, err
	}
	if fn == nil {
		return Snapshot[T]{}, ErrInvalidValue
	}
	if err = fn(&s.Value); err != nil {
		return Snapshot[T]{}, err
	}
	return Save(ctx, m, d, s, opts...)
}
func Get[T, V any](ctx context.Context, m *Manager, d *Definition[T], selectValue func(T) V, opts ...Option) (V, error) {
	var zero V
	if selectValue == nil {
		return zero, ErrInvalidValue
	}
	s, err := Load(ctx, m, d, opts...)
	if err != nil {
		return zero, err
	}
	return selectValue(s.Value), nil
}
func Exists[T any](ctx context.Context, m *Manager, d *Definition[T], opts ...Option) (bool, error) {
	k, err := key(ctx, m, d, opts)
	if err != nil {
		return false, err
	}
	_, err = repository.LoadFresh(ctx, m.repo, k)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
func Reset[T any](ctx context.Context, m *Manager, d *Definition[T], opts ...Option) (Snapshot[T], error) {
	return Update(ctx, m, d, func(v *T) error {
		def, err := d.decode(d.defaults)
		if err == nil {
			*v = def
		}
		return err
	}, opts...)
}
func setLock[T any](ctx context.Context, m *Manager, d *Definition[T], name string, locked bool, opts ...Option) error {
	k, err := key(ctx, m, d, opts)
	if err != nil {
		return err
	}
	found := false
	for _, f := range d.fields {
		if f.name == name {
			found = true
			break
		}
	}
	if !found {
		return ErrMissingSetting
	}
	r, err := repository.LoadFresh(ctx, m.repo, k)
	if errors.Is(err, ErrNotFound) {
		s, e := snapshot(m, d, k, repository.Record{})
		if e != nil {
			return e
		}
		initialLock := ""
		if locked {
			initialLock = name
		}
		_, e = saveAt(ctx, m, d, s, k, initialLock)
		return e
	}
	if err != nil {
		return err
	}
	next := r.Clone()
	if locked {
		next.Locked[name] = true
	} else {
		delete(next.Locked, name)
	}
	_, err = m.repo.CompareAndSwap(ctx, k, r.Version, next)
	return err
}
func Lock[T any](ctx context.Context, m *Manager, d *Definition[T], name string, opts ...Option) error {
	return setLock(ctx, m, d, name, true, opts...)
}
func Unlock[T any](ctx context.Context, m *Manager, d *Definition[T], name string, opts ...Option) error {
	return setLock(ctx, m, d, name, false, opts...)
}

// Export returns an independent JSON map; encrypted fields are always excluded.
func Export[T any](ctx context.Context, m *Manager, d *Definition[T], opts ...Option) (map[string]json.RawMessage, error) {
	s, err := Load(ctx, m, d, opts...)
	if err != nil {
		return nil, err
	}
	p, err := d.encode(s.Value)
	if err != nil {
		return nil, err
	}
	for _, f := range d.fields {
		if f.encrypted {
			delete(p, f.name)
		}
	}
	return p, nil
}
