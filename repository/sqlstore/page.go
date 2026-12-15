package sqlstore

import (
	"context"
	"encoding/json"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
)

// VisitScope streams one bounded page in one query. The callback must not
// issue SQL on this connection. It receives a detached record per call.
func (s *Store) VisitScope(ctx context.Context, scope, after string, limit int, visit func(string, repository.Record) error) error {
	if limit < 1 || limit > 100 || scope == "" || s.root == nil || visit == nil {
		return repository.ErrInvalidRecord
	}
	rows, e := s.root.QueryContext(ctx, s.query("SELECT id,scope_key,group_name,version,payload FROM settings_groups WHERE scope_key=? AND deleted=0 AND group_name>? ORDER BY group_name LIMIT ?"), scope, after, limit)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var id, storedScope, name string
		var version int64
		var payload []byte
		if e = rows.Scan(&id, &storedScope, &name, &version, &payload); e != nil {
			return e
		}
		expected, err := identity(repository.GroupKey{Scope: scope, Group: name})
		var rec repository.Record
		if err != nil || expected != id || storedScope != scope || version < 1 || json.Unmarshal(payload, &rec) != nil || rec.Version != uint64(version) {
			return repository.ErrInvalidRecord
		}
		if e = visit(name, rec); e != nil {
			return e
		}
	}
	return rows.Err()
}
