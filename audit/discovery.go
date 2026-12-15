package audit

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"strings"
)

type scopeReader interface {
	VisitScope(context.Context, string, string, int, func(string, repository.Record) error) error
}

// PendingTargets discovers nonempty outboxes for a trusted system worker.
// Start with an empty cursor. A non-empty next cursor must be followed even
// when the page is empty. Rescan from the start to catch concurrent inserts.
// This privileged method returns cross-tenant identifiers, never event bodies.
func (r *Repository) PendingTargets(ctx context.Context, after string, limit int) ([]repository.GroupKey, string, error) {
	src, ok := r.source.(scopeReader)
	if !ok || limit < 1 || limit > 100 {
		return nil, "", ErrInvalidConfig
	}
	if after != "" {
		if len(after) != 64 || strings.ToLower(after) != after {
			return nil, "", ErrInvalidConfig
		}
		if _, err := hex.DecodeString(after); err != nil {
			return nil, "", ErrInvalidConfig
		}
	}
	var targets []repository.GroupKey
	var count int
	var next string
	err := src.VisitScope(ctx, outboxScope, after, limit, func(name string, record repository.Record) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw := record.Values["outbox"]
		var box outbox
		if len(raw) > maxJournalBytes || json.Unmarshal(raw, &box) != nil || len(box.Events) > 1000 {
			return ErrCorrupt
		}
		expected, err := journalKey(box.Target)
		if err != nil || expected.Group != name {
			return ErrCorrupt
		}
		if len(box.Events) > 0 {
			targets = append(targets, box.Target)
		}
		count++
		if count == limit {
			next = name
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return targets, next, nil
}
