package settings_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	s "github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/audit"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/cache"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
)

func TestCustomScopesRejectBuiltins(t *testing.T) {
	for _, name := range []string{"global", "tenant", "user", "brand"} {
		for _, id := range []string{"", "abc"} {
			if _, err := scope.Custom(name, id).Key(); !errors.Is(err, scope.ErrUnknownScope) {
				t.Errorf("accepted reserved kind %q", name)
			}
		}
	}
	if _, err := scope.Custom("project", "abc").Key(); err != nil {
		t.Fatal(err)
	}
}
func TestAtomicInitialLockAndCachedDiscovery(t *testing.T) {
	type app struct {
		Region string `settings:"region"`
	}
	ctx := audit.WithActor(context.Background(), "operator")
	base := memory.New()
	c, err := cache.NewMemory(20)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := cache.NewTransactional(base, c, cache.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	repo, err := audit.New(tx, audit.Config{OutboxCapacity: 1})
	if err != nil {
		t.Fatal(err)
	}
	d := s.Define("app", app{Region: "AE"})
	m := s.New(repo)
	if err = s.Register(m, d); err != nil {
		t.Fatal(err)
	}
	if err = s.Lock(ctx, m, d, "region"); err != nil {
		t.Errorf("lock: %v", err)
	}
	k := repository.GroupKey{Scope: "global", Group: "app"}
	record, err := base.Load(ctx, k)
	if err != nil || !record.Locked["region"] || record.Version != 1 {
		t.Errorf("initial lock was not atomic: version=%d err=%v", record.Version, err)
	}
	page, _, err := repo.PendingTargets(ctx, "", 10)
	if err != nil || len(page) != 1 || page[0] != k {
		t.Errorf("discovery through cache: %v", err)
	}
	if _, err = s.Update(ctx, m, d, func(v *app) error { v.Region = "CA"; return nil }); !errors.Is(err, s.ErrLockedSetting) {
		t.Errorf("expected locked field: %v", err)
	}
	if err = s.Unlock(ctx, m, d, "region"); !errors.Is(err, audit.ErrOutboxFull) {
		t.Fatal("expected full outbox")
	}
	record, err = base.Load(ctx, k)
	if err != nil || !record.Locked["region"] || record.Version != 1 {
		t.Error("failed unlock changed the record")
	}
}
func TestAuditJoinedWrites(t *testing.T) {
	for _, rollback := range []bool{false, true} {
		ctx := audit.WithActor(context.Background(), "operator")
		base := memory.New()
		count := 0
		repo, err := audit.New(base, audit.Config{OutboxCapacity: 1, Notify: func(context.Context, audit.Entry) error { count++; return nil }})
		if err != nil {
			t.Fatal(err)
		}
		key := func(i int) repository.GroupKey {
			return repository.GroupKey{Scope: "global", Group: fmt.Sprintf("app%d", i)}
		}
		err = repo.Transact(ctx, func(tx repository.Repository) error {
			var wg sync.WaitGroup
			for i := range 8 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if _, e := tx.Create(ctx, key(i), repository.Record{}); e != nil {
						t.Error(e)
					}
				}()
			}
			wg.Wait()
			if rollback {
				_, _ = tx.Create(ctx, key(0), repository.Record{})
			}
			return nil
		})
		if rollback {
			if err == nil || count != 0 {
				t.Fatal("ignored error did not roll back")
			}
			if _, e := base.Load(ctx, key(1)); !errors.Is(e, repository.ErrNotFound) {
				t.Fatal("partial commit")
			}
		} else if err != nil || count != 8 {
			t.Fatalf("committed notifications=%d err=%v", count, err)
		}
	}
}
