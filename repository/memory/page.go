package memory

import (
	"context"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"sort"
)

// groupNames lists the next bounded page of non-deleted names in a scope.
func (s *Store) groupNames(ctx context.Context, scope, after string, limit int) ([]string, error) {
	if limit < 1 || limit > 100 || scope == "" {
		return nil, repository.ErrInvalidRecord
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, limit+1)
	for k, v := range s.records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !v.deleted && k.Scope == scope && k.Group > after {
			i := sort.SearchStrings(names, k.Group)
			if i >= limit {
				continue
			}
			names = append(names, "")
			copy(names[i+1:], names[i:])
			names[i] = k.Group
			if len(names) > limit {
				names = names[:limit]
			}
		}
	}
	return names, ctx.Err()
}

// VisitScope releases the map lock before invoking the callback.
func (s *Store) VisitScope(ctx context.Context, scope, after string, limit int, visit func(string, repository.Record) error) error {
	if visit == nil {
		return repository.ErrInvalidRecord
	}
	names, e := s.groupNames(ctx, scope, after, limit)
	if e != nil {
		return e
	}
	for _, name := range names {
		rec, e := s.Load(ctx, repository.GroupKey{Scope: scope, Group: name})
		if e == repository.ErrNotFound {
			continue
		}
		if e != nil {
			return e
		}
		if e = visit(name, rec); e != nil {
			return e
		}
	}
	return nil
}
