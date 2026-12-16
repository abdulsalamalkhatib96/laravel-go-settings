package integration

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/redisstore"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/sqlstore"
	"github.com/redis/go-redis/v9"
)

// Run only against disposable databases. This mixed profile checks every
// acknowledged version and value after concurrent writes.
func TestMixedProfile(t *testing.T) {
	if os.Getenv("SETTINGS_MIXED_PROFILE") != "1" {
		t.Skip("requires disposable storage")
	}
	for _, tc := range []struct {
		name, driver, dsn string
		dialect           sqlstore.Dialect
	}{
		{"sqlite", "sqlite3", filepath.Join(t.TempDir(), "mixed.db"), sqlstore.SQLite},
		{"mysql", "mysql", os.Getenv("SETTINGS_TEST_MYSQL"), sqlstore.MySQL},
		{"postgres", "pgx", os.Getenv("SETTINGS_TEST_POSTGRES"), sqlstore.PostgreSQL},
		{"redis", "redis", os.Getenv("SETTINGS_TEST_REDIS"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.dsn == "" {
				t.Skip("service not configured")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			if tc.driver == "redis" {
				client := redis.NewClient(&redis.Options{Addr: tc.dsn, MaxRetries: -1})
				defer client.Close()
				s, err := redisstore.New(func(ctx context.Context, script string, keys []string, args ...any) (any, error) {
					return client.Eval(ctx, script, keys, args...).Result()
				}, fmt.Sprintf("test:%d", time.Now().UnixNano()))
				if err != nil {
					t.Fatal(err)
				}
				exerciseMixed(t, ctx, s)
				return
			}
			db, err := sql.Open(tc.driver, tc.dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if tc.dialect == sqlstore.SQLite {
				db.SetMaxOpenConns(1)
			}
			s, err := sqlstore.New(db, tc.dialect)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			exerciseMixed(t, ctx, s)
		})
	}
}

func exerciseMixed(t *testing.T, ctx context.Context, s repository.Repository) {
	const workers = 8
	const perWorker = 250
	const tenants = 32
	group := fmt.Sprintf("mixed_%d", time.Now().UnixNano())
	keys := make([]repository.GroupKey, tenants)
	for i := range keys {
		keys[i] = repository.GroupKey{Scope: fmt.Sprintf("tenant-%d", i), Group: group}
		if _, err := s.Create(ctx, keys[i], repository.Record{Values: map[string]json.RawMessage{"revision": json.RawMessage("0"), "tenant": json.RawMessage(strconv.Itoa(i))}}); err != nil {
			t.Fatal(err)
		}
	}
	type sample struct {
		elapsed         time.Duration
		index           int
		conflict, write bool
	}
	samples := make(chan sample, workers*perWorker)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for worker := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := range perWorker {
				item := sample{index: (worker*7 + i) % tenants, write: i%10 == 0}
				// Concurrent writers share one hot tenant on alternate updates.
				if i%20 == 0 {
					item.index = 0
				}
				key := keys[item.index]
				began := time.Now()
				r, err := s.Load(ctx, key)
				if err != nil {
					t.Error(err)
					return
				}
				if string(r.Values["tenant"]) != strconv.Itoa(item.index) || string(r.Values["revision"]) != strconv.FormatUint(r.Version-1, 10) {
					t.Error("inconsistent snapshot")
					return
				}
				if item.write {
					r.Values["revision"] = json.RawMessage(strconv.FormatUint(r.Version, 10))
					_, err = s.CompareAndSwap(ctx, key, r.Version, r)
					item.conflict = errors.Is(err, repository.ErrVersionConflict)
					if err != nil && !item.conflict {
						t.Error(err)
						return
					}
				}
				item.elapsed = time.Since(began)
				samples <- item
			}
		}()
	}
	close(start)
	wg.Wait()
	close(samples)
	if t.Failed() {
		return
	}
	var reads, writes []time.Duration
	var conflicts int
	var committed [tenants]uint64
	for v := range samples {
		if !v.write {
			reads = append(reads, v.elapsed)
			continue
		}
		writes = append(writes, v.elapsed)
		if v.conflict {
			conflicts++
		} else {
			committed[v.index]++
		}
	}
	if len(reads) != 1800 || len(writes) != 200 || committed[0] == 0 {
		t.Fatal("incomplete workload")
	}
	for i, k := range keys {
		r, e := s.Load(ctx, k)
		if e != nil || r.Version != committed[i]+1 || string(r.Values["revision"]) != strconv.FormatUint(committed[i], 10) || string(r.Values["tenant"]) != strconv.Itoa(i) {
			t.Fatalf("tenant %d final snapshot mismatch: %v", i, e)
		}
	}
	slices.Sort(reads)
	slices.Sort(writes)
	t.Logf("mixed profile: workers=%d tenants=%d reads=%d writes=%d conflicts=%d read_p95=%s load_and_cas_p95=%s", workers, tenants, len(reads), len(writes), conflicts, reads[(len(reads)*95-1)/100], writes[(len(writes)*95-1)/100])
}
