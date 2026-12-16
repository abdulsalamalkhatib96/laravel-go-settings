package cache

import (
	"context"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

// VisitScope delegates privileged scans to the authoritative store. Never
// cache cross-tenant pages or answer them from a stale point-read cache.
func (r *TransactionalRepository) VisitScope(ctx context.Context, scope, after string, limit int, visit func(string, repository.Record) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	src, ok := r.tx.(interface {
		VisitScope(context.Context, string, string, int, func(string, repository.Record) error) error
	})
	if !ok || visit == nil {
		return ErrInvalidConfig
	}
	return src.VisitScope(ctx, scope, after, limit, visit)
}
