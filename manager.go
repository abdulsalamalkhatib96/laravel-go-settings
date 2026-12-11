package settings

import (
	"context"
	"sync"
	"time"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
)

type Manager struct {
	repo      repository.Repository
	encrypter encryption.Encrypter
	mu        sync.RWMutex
	registry  map[string]any
}
type ManagerOption func(*Manager)

func WithEncryption(e encryption.Encrypter) ManagerOption {
	return func(m *Manager) { m.encrypter = e }
}
func New(repo repository.Repository, opts ...ManagerOption) *Manager {
	m := &Manager{repo: repo, registry: map[string]any{}}
	for _, o := range opts {
		o(m)
	}
	return m
}
func Register[T any](m *Manager, d *Definition[T]) error {
	if m == nil || m.repo == nil {
		return ErrRepositoryUnavailable
	}
	if d == nil {
		return ErrInvalidType
	}
	if d.err != nil {
		return d.err
	}
	for _, f := range d.fields {
		if f.encrypted && m.encrypter == nil {
			return ErrEncryptionFailed
		}
	}
	if checker, ok := m.repo.(interface{ CheckRetainedFields(string, []string) error }); ok {
		allowed := make([]string, 0, len(d.fields))
		for _, f := range d.fields {
			if !f.encrypted {
				allowed = append(allowed, f.name)
			}
		}
		if err := checker.CheckRetainedFields(d.group, allowed); err != nil {
			return err
		}
	}
	if _, err := d.prepare(d.defaults); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.registry[d.group]; exists {
		return ErrDuplicateGroup
	}
	m.registry[d.group] = d
	return nil
}

type options struct{ scope scope.Scope }
type Option func(*options)

func WithScope(s scope.Scope) Option { return func(o *options) { o.scope = s } }
func key[T any](ctx context.Context, m *Manager, d *Definition[T], opts []Option) (repository.GroupKey, error) {
	if err := ctx.Err(); err != nil {
		return repository.GroupKey{}, err
	}
	if m == nil || m.repo == nil {
		return repository.GroupKey{}, ErrRepositoryUnavailable
	}
	if d == nil {
		return repository.GroupKey{}, ErrInvalidType
	}
	m.mu.RLock()
	registered := m.registry[d.group]
	m.mu.RUnlock()
	if registered != d {
		return repository.GroupKey{}, ErrUnregistered
	}
	o := options{scope: scope.Global()}
	for _, opt := range opts {
		opt(&o)
	}
	s, err := o.scope.Key()
	return repository.GroupKey{Scope: s, Group: d.group}, err
}

type Snapshot[T any] struct {
	Value     T
	Version   uint64
	UpdatedAt time.Time
	owner     *Manager
	key       repository.GroupKey
	version   uint64
}
