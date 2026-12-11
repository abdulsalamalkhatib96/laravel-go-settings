package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	settings "github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/audit"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
)

func TestAuditRestoreIsolationAndLocks(t *testing.T) {
	ctx := audit.WithActor(context.Background(), "admin-1")
	store := memory.New()
	notified, failures := 0, 0
	repo, err := audit.New(store, audit.Config{
		MaxEntries: 4,
		RetainFields: map[string][]string{"example": {"count"}},
		Notify: func(context.Context, audit.Entry) error {
			notified++
			return errors.New("notification failed")
		},
		OnNotifyError: func(err error) {
			if !errors.Is(err, audit.ErrNotification) {
				t.Error(err)
			}
			failures++
		},
	})
	if err != nil { t.Fatal(err) }
	enc, err := encryption.New("k1", map[string][]byte{"k1": make([]byte, 32)})
	if err != nil { t.Fatal(err) }
	m := settings.New(repo, settings.WithEncryption(enc))
	d := settings.Define("example", config{Secret: "initial-secret"})
	if err := settings.Register(m, d); err != nil { t.Fatal(err) }
	a := settings.WithScope(scope.Brand("a"))
	if _, err := settings.Update(context.Background(), m, d, func(c *config) error { c.Count = 3; return nil }, a); !errors.Is(err, audit.ErrActorRequired) {
		t.Fatalf("missing actor: %v", err)
	}
	first, err := settings.Update(ctx, m, d, func(c *config) error { c.Count = 7; return nil }, a)
	if err != nil { t.Fatal(err) }
	second, err := settings.Update(ctx, m, d, func(c *config) error { c.Count = 8; c.Secret = "new-secret"; return nil }, a)
	if err != nil { t.Fatal(err) }
	history, err := settings.AuditHistory(ctx, m, d, 0, 10, a)
	if err != nil || len(history) != 2 || history[0].Version != second.Version || history[0].Actor != "admin-1" || !history[0].HasSnapshot {
		t.Fatalf("history: %+v %v", history, err)
	}
	b, _ := json.Marshal(history)
	if string(b) == "" { t.Fatal("empty history JSON") }
	key, _ := scope.Brand("a").Key()
	patch, err := repo.Retained(ctx, repository.GroupKey{Scope:key, Group:"example"}, first.Version)
	if err != nil || len(patch) != 1 || string(patch["count"]) != "7" { t.Fatalf("retained patch: %v", err) }
	if _, err := settings.RestoreVersion(ctx, m, d, first.Version, second.Version+1, a); !errors.Is(err, settings.ErrVersionConflict) { t.Fatal(err) }
	restored, err := settings.RestoreVersion(ctx, m, d, first.Version, second.Version, a)
	if err != nil || restored.Value.Count != 7 || restored.Value.Secret != "new-secret" || restored.Version <= second.Version { t.Fatalf("restore: %v", err) }
	if err := settings.Lock(ctx, m, d, "count", a); err != nil { t.Fatal(err) }
	latest, err := settings.Refresh(ctx, m, d, a)
	if err != nil { t.Fatal(err) }
	if _, err := settings.RestoreVersion(ctx, m, d, second.Version, latest.Version, a); !errors.Is(err, settings.ErrLockedSetting) { t.Fatalf("lock bypass: %v", err) }
	history, err = settings.AuditHistory(ctx, m, d, 0, 10, settings.WithScope(scope.Brand("other")))
	if err != nil || len(history) != 0 { t.Fatalf("scope leak: %v", err) }
	if notified != 4 || failures != 4 { t.Fatalf("notifications: %d/%d", notified, failures) }
}

func TestEncryptedAuditRetentionRejected(t *testing.T) {
	repo, err := audit.New(memory.New(), audit.Config{RetainFields: map[string][]string{"example": {"secret"}}})
	if err != nil { t.Fatal(err) }
	enc, err := encryption.New("k", map[string][]byte{"k": make([]byte,32)})
	if err != nil { t.Fatal(err) }
	m := settings.New(repo, settings.WithEncryption(enc))
	if err := settings.Register(m, settings.Define("example", config{})); !errors.Is(err, audit.ErrInvalidConfig) { t.Fatal(err) }
}
