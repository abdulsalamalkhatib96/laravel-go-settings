package settings

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/audit"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

var ErrAuditUnsupported = errors.New("settings: audit repository required")

type auditReader interface {
	History(context.Context, repository.GroupKey, uint64, int) ([]audit.Entry, error)
	Retained(context.Context, repository.GroupKey, uint64) (map[string]json.RawMessage, error)
}

// AuditHistory returns metadata for one explicitly authorized scope and group.
func AuditHistory[T any](ctx context.Context, m *Manager, d *Definition[T], before uint64, limit int, opts ...Option) ([]audit.Entry, error) {
	k, err := key(ctx, m, d, opts)
	if err != nil {
		return nil, err
	}
	r, ok := m.repo.(auditReader)
	if !ok {
		return nil, ErrAuditUnsupported
	}
	return r.History(ctx, k, before, limit)
}

// RestoreVersion restores only retained, currently declared non-encrypted
// fields from a historical version in the same scope. Current secrets and
// locks remain protected. ExpectedVersion must match the current version.
// Restore creates a new version and audit entry; it never rewinds versions.
func RestoreVersion[T any](ctx context.Context, m *Manager, d *Definition[T], historical, expected uint64, opts ...Option) (Snapshot[T], error) {
	var zero Snapshot[T]
	k, err := key(ctx, m, d, opts)
	if err != nil {
		return zero, err
	}
	r, ok := m.repo.(auditReader)
	if !ok {
		return zero, ErrAuditUnsupported
	}
	if historical == 0 || expected == 0 || historical >= expected {
		return zero, ErrInvalidValue
	}
	patch, err := r.Retained(ctx, k, historical)
	if err != nil {
		return zero, err
	}
	s, err := Refresh(ctx, m, d, opts...)
	if err != nil {
		return zero, err
	}
	if s.Version != expected {
		return zero, ErrVersionConflict
	}
	allowed := make(map[string]bool, len(d.fields))
	for _, f := range d.fields {
		allowed[f.name] = !f.encrypted
	}
	values, err := d.encode(s.Value)
	if err != nil {
		return zero, err
	}
	for name, raw := range patch {
		if !allowed[name] {
			return zero, ErrInvalidValue
		}
		values[name] = append(json.RawMessage(nil), raw...)
	}
	s.Value, err = d.prepare(values)
	if err != nil {
		return zero, err
	}
	return Save(ctx, m, d, s, opts...)
}
