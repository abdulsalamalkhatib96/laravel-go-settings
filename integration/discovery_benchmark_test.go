package integration

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/audit"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/sqlstore"
	"path/filepath"
	"testing"
)

func BenchmarkDiscoverSQLite(b *testing.B) {
	ctx := audit.WithActor(context.Background(), "benchmark")
	conn, e := sql.Open("sqlite3", filepath.Join(b.TempDir(), "bench.db"))
	if e != nil {
		b.Fatal(e)
	}
	defer conn.Close()
	store, e := sqlstore.New(conn, sqlstore.SQLite)
	if e != nil {
		b.Fatal(e)
	}
	if e = store.Migrate(ctx); e != nil {
		b.Fatal(e)
	}
	if _, e = conn.ExecContext(ctx, "CREATE INDEX outbox_page ON settings_groups(scope_key,deleted,group_name)"); e != nil {
		b.Fatal(e)
	}
	r, e := audit.New(store, audit.Config{OutboxCapacity: 10})
	if e != nil {
		b.Fatal(e)
	}
	for i := 0; i < 100; i++ {
		k := repository.GroupKey{Group: "region", Scope: fmt.Sprintf("tenant-%d", i)}
		if _, e = r.Create(ctx, k, repository.Record{}); e != nil {
			b.Fatal(e)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		page, _, e := r.PendingTargets(ctx, "", 100)
		if e != nil || len(page) != 100 {
			b.Fatal(e)
		}
	}
}
