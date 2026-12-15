package audit

import (
	"context"
	"errors"
	"testing"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
)

func TestOutboxCapacityRetentionAndRetry(t *testing.T) {
	ctx := WithActor(context.Background(), "admin")
	base := memory.New()
	cfg := Config{MaxEntries: 1, OutboxCapacity: 2}
	r, err := New(base, cfg)
	if err != nil {
		t.Fatal(err)
	}
	k := repository.GroupKey{Scope: "global", Group: "payments"}
	first, err := r.Create(ctx, k, repository.Record{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.CompareAndSwap(ctx, k, first.Version, first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CompareAndSwap(ctx, k, second.Version, second); !errors.Is(err, ErrOutboxFull) {
		t.Fatalf("capacity: %v", err)
	}
	rec, err := r.Load(ctx, k)
	if err != nil || rec.Version != second.Version {
		t.Fatalf("full outbox left partial write: %v", err)
	}
	history, err := r.History(ctx, k, 0, 10)
	if err != nil || len(history) != 1 || history[0].Version != second.Version {
		t.Fatalf("history: %+v %v", history, err)
	}
	// Recreate the decorator to simulate process restart.
	restarted, err := New(base, cfg)
	if err != nil {
		t.Fatal(err)
	}
	events, err := restarted.PendingEvents(ctx, k, 10)
	if err != nil || len(events) != 2 || events[0].Entry.Version != first.Version {
		t.Fatalf("pending: %+v %v", events, err)
	}
	failure := errors.New("destination unavailable")
	if n, err := restarted.PublishPending(ctx, k, 10, func(context.Context, Event) error { return failure }); n != 0 || !errors.Is(err, failure) {
		t.Fatalf("publish failure: %d %v", n, err)
	}
	again, err := restarted.PendingEvents(ctx, k, 10)
	if err != nil || len(again) != 2 || again[0].ID != events[0].ID {
		t.Fatalf("retry lost event: %+v %v", again, err)
	}
	if n, err := restarted.PublishPending(ctx, k, 10, func(context.Context, Event) error { return nil }); n != 2 || err != nil {
		t.Fatalf("publish: %d %v", n, err)
	}
	if err := restarted.MarkDelivered(ctx, k, events[0].ID); err != nil {
		t.Fatal(err)
	}
	if pending, err := restarted.PendingEvents(ctx, k, 10); err != nil || len(pending) != 0 {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if _, err := restarted.CompareAndSwap(ctx, k, second.Version, second); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.Load(ctx, repository.GroupKey{Scope: outboxScope, Group: "arbitrary"}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("reserved namespace exposed")
	}
}

func TestTargetDiscovery(t *testing.T) {
	ctx := WithActor(context.Background(), "system")
	r, e := New(memory.New(), Config{OutboxCapacity: 1})
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"a", "b", "c"} {
		k := repository.GroupKey{Group: "region", Scope: name}
		if _, e := r.Create(ctx, k, repository.Record{}); e != nil {
			t.Fatal(e)
		}
		if name == "b" {
			if _, e := r.PublishPending(ctx, k, 1, func(context.Context, Event) error { return nil }); e != nil {
				t.Fatal(e)
			}
		}
	}
	seen := map[string]int{}
	cursor := ""
	for i := 0; i < 4; i++ {
		page, next, e := r.PendingTargets(ctx, cursor, 1)
		if e != nil {
			t.Fatal(e)
		}
		for _, k := range page {
			seen[k.Scope]++
		}
		cursor = next
		if next == "" {
			break
		}
	}
	if cursor != "" || seen["a"] != 1 || seen["c"] != 1 || len(seen) != 2 {
		t.Fatal(seen)
	}
	if _, _, e := r.PendingTargets(ctx, "bad", 1); !errors.Is(e, ErrInvalidConfig) {
		t.Fatal(e)
	}
}
