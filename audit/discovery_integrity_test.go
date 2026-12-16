package audit

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
)

func TestDiscoveryRejectsCorruptEvents(t *testing.T) {
	for name, edit := range map[string]func(*outbox){
		"null":     func(b *outbox) { b.Events = nil },
		"id":       func(b *outbox) { b.Events[0].ID = "invalid" },
		"scope":    func(b *outbox) { b.Events[0].Entry.Scope = "other" },
		"repeated": func(b *outbox) { b.Events = append(b.Events, b.Events[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			ctx := WithActor(context.Background(), "audit-test")
			base := memory.New()
			r, err := New(base, Config{MaxEntries: 1, OutboxCapacity: 2})
			if err != nil {
				t.Fatal(err)
			}
			k := repository.GroupKey{Scope: "global", Group: "region"}
			if _, err = r.Create(ctx, k, repository.Record{}); err != nil {
				t.Fatal(err)
			}
			key, err := journalKey(k)
			if err != nil {
				t.Fatal(err)
			}
			key.Scope = outboxScope
			rec, err := base.Load(ctx, key)
			if err != nil {
				t.Fatal(err)
			}
			var box outbox
			if err = json.Unmarshal(rec.Values["outbox"], &box); err != nil {
				t.Fatal(err)
			}
			edit(&box)
			rec.Values["outbox"], err = json.Marshal(box)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = base.CompareAndSwap(ctx, key, rec.Version, rec); err != nil {
				t.Fatal(err)
			}
			if page, next, err := r.PendingTargets(ctx, "", 1); !errors.Is(err, ErrCorrupt) || page != nil || next != "" {
				t.Errorf("discovery accepted corrupt events: %v", err)
			}
			if events, err := r.PendingEvents(ctx, k, 1); !errors.Is(err, ErrCorrupt) || events != nil {
				t.Errorf("read accepted corrupt events: %v", err)
			}
		})
	}
}

func TestDiscoveryRejectsMissingEventsAfterValidRow(t *testing.T) {
	ctx := WithActor(context.Background(), "worker")
	base := memory.New()
	r, err := New(base, Config{OutboxCapacity: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range []string{"first", "second"} {
		if _, err := r.Create(ctx, repository.GroupKey{Scope: "global", Group: group}, repository.Record{}); err != nil {
			t.Fatal(err)
		}
	}
	targets, _, err := r.PendingTargets(ctx, "", 3)
	if err != nil || len(targets) != 2 {
		t.Fatal("seed failed", err)
	}
	key, err := journalKey(targets[1])
	if err != nil {
		t.Fatal(err)
	}
	key.Scope = outboxScope
	rec, err := base.Load(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	rec.Values["outbox"], err = json.Marshal(map[string]any{"target": targets[1]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = base.CompareAndSwap(ctx, key, rec.Version, rec); err != nil {
		t.Fatal(err)
	}
	if page, next, err := r.PendingTargets(ctx, "", 2); !errors.Is(err, ErrCorrupt) || page != nil || next != "" {
		t.Errorf("partial page escaped: %v", err)
	}
}
