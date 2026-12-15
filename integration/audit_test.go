package integration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/audit"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/sqlstore"
)

func TestDurableAuditOutboxSQL(t *testing.T) {
	cases := []struct {
		name, driver, dsn string
		dialect           sqlstore.Dialect
	}{
		{"sqlite", "sqlite3", "", sqlstore.SQLite},
		{"mysql", "mysql", os.Getenv("SETTINGS_TEST_MYSQL"), sqlstore.MySQL},
		{"postgres", "pgx", os.Getenv("SETTINGS_TEST_POSTGRES"), sqlstore.PostgreSQL},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.dialect == sqlstore.SQLite {
				tc.dsn = filepath.Join(t.TempDir(), "audit.db")
			} else if tc.dsn == "" {
				t.Skip("service not configured")
			}
			db, err := sql.Open(tc.driver, tc.dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			ctx = audit.WithActor(ctx, "integration-test")
			store, err := sqlstore.New(db, tc.dialect)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			cfg := audit.Config{MaxEntries: 1, OutboxCapacity: 1}
			r, err := audit.New(store, cfg)
			if err != nil {
				t.Fatal(err)
			}
			k := repository.GroupKey{Scope: "global", Group: fmt.Sprintf("audit_%d", time.Now().UnixNano())}
			rec, err := r.Create(ctx, k, repository.Record{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.CompareAndSwap(ctx, k, rec.Version, rec); !errors.Is(err, audit.ErrOutboxFull) {
				t.Fatalf("expected full: %v", err)
			}
			// A fresh decorator must read the persisted version and event.
			restarted, err := audit.New(store, cfg)
			if err != nil {
				t.Fatal(err)
			}
			current, err := restarted.Load(ctx, k)
			if err != nil || current.Version != rec.Version {
				t.Fatalf("partial write: %v", err)
			}
			targets, _, err := restarted.PendingTargets(ctx, "", 100)
			if err != nil || !slices.Contains(targets, k) {
				t.Fatal("missing durable target", err)
			}
			pending, err := restarted.PendingEvents(ctx, k, 10)
			if err != nil || len(pending) != 1 || pending[0].Entry.Version != rec.Version {
				t.Fatalf("durable outbox: %v %v", pending, err)
			}
			if n, err := restarted.PublishPending(ctx, k, 10, func(context.Context, audit.Event) error { return nil }); n != 1 || err != nil {
				t.Fatalf("delivery: %d %v", n, err)
			}
			next, err := restarted.CompareAndSwap(ctx, k, rec.Version, rec)
			if err != nil || next.Version <= rec.Version {
				t.Fatalf("capacity not released: %v", err)
			}
		})
	}
}
