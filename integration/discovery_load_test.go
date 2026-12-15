package integration

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/audit"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/sqlstore"
)

func TestDiscoveryProfile(t *testing.T) {
	if os.Getenv("SETTINGS_DISCOVERY_PROFILE") != "1" {
		t.Skip("requires disposable storage")
	}
	for _, tc := range []struct {
		name, driver, dsn string
		dialect           sqlstore.Dialect
	}{
		{"sqlite", "sqlite3", filepath.Join(t.TempDir(), "profile.db"), sqlstore.SQLite},
		{"mysql", "mysql", os.Getenv("SETTINGS_TEST_MYSQL"), sqlstore.MySQL},
		{"postgres", "pgx", os.Getenv("SETTINGS_TEST_POSTGRES"), sqlstore.PostgreSQL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.dsn == "" {
				t.Skip("service not configured")
			}
			db, err := sql.Open(tc.driver, tc.dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			ctx = audit.WithActor(ctx, "profile")
			store, err := sqlstore.New(db, tc.dialect)
			if err != nil {
				t.Fatal(err)
			}
			if err = store.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			r, err := audit.New(store, audit.Config{MaxEntries: 1, OutboxCapacity: 2})
			if err != nil {
				t.Fatal(err)
			}
			group := fmt.Sprintf("profile_%d", time.Now().UnixNano())
			want := map[repository.GroupKey]bool{}
			for i := range 300 {
				k := repository.GroupKey{Scope: fmt.Sprintf("tenant-%d", i), Group: group}
				if _, err = r.Create(ctx, k, repository.Record{}); err != nil {
					t.Fatal(err)
				}
				if i%3 == 0 {
					n, err := r.PublishPending(ctx, k, 1, func(context.Context, audit.Event) error { return nil })
					if err != nil || n != 1 {
						t.Fatalf("drain count %d, err %v", n, err)
					}
				} else {
					want[k] = true
				}
			}
			var timings []time.Duration
			for range 10 {
				seen := map[repository.GroupKey]bool{}
				cursor := ""
				for {
					start := time.Now()
					page, next, err := r.PendingTargets(ctx, cursor, 100)
					timings = append(timings, time.Since(start))
					if err != nil {
						t.Fatal(err)
					}
					if len(page) > 100 {
						t.Fatal("page size exceeded")
					}
					for _, k := range page {
						if k.Group != group {
							continue
						}
						if seen[k] {
							t.Fatal("duplicate target")
						}
						seen[k] = true
					}
					if next == "" {
						break
					}
					if next <= cursor {
						t.Fatal("cursor did not advance")
					}
					cursor = next
				}
				if !maps.Equal(seen, want) {
					t.Fatalf("expected %d active targets, found %d", len(want), len(seen))
				}
			}
			slices.Sort(timings)
			t.Logf("discovery profile: engine=%s seeded=300 drained=100 passes=10 pages=%d page_p95=%s", tc.name, len(timings), timings[(len(timings)*95+99)/100-1])
		})
	}
}
