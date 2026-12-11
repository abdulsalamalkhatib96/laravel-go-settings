package laravel

import (
	"context"
	"errors"
	"testing"

	settings "github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/audit"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
	framework "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
)

func TestNativeAuditCommands(t *testing.T) {
	type payment struct {
		Enabled bool `settings:"enabled"`
	}
	def := settings.Define("payments", payment{Enabled: true})
	repo, err := audit.New(memory.New(), audit.Config{RetainFields: map[string][]string{"payments": {"enabled"}}})
	if err != nil {
		t.Fatal(err)
	}
	manager := settings.New(repo)
	if err := settings.Register(manager, def); err != nil {
		t.Fatal(err)
	}
	group, err := BindAuditGroup(def)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(manager, Options{AuditGroups: []AuditGroup{group}}); !errors.Is(err, settings.ErrInvalidValue) {
		t.Fatal("authorization not required")
	}
	pkg, err := New(manager, Options{
		AuditGroups: []AuditGroup{group},
		AuthorizeAudit: func(_ context.Context, operation, group string, target scope.Scope) (string, error) {
			key, _ := target.Key()
			if group != "payments" || key != "global" {
				return "", errors.New("denied")
			}
			return "cli-admin", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	client := laraveltest.New(t, framework.Options{Packages: []framework.Package{pkg}, Drivers: []db.Driver{sqlite.Driver}}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}))
	ctx := audit.WithActor(client.Context(), "seed")
	first, err := settings.Update(ctx, manager, def, func(v *payment) error { v.Enabled = true; return nil })
	if err != nil || first.Version != 1 {
		t.Fatalf("seed: %v", err)
	}
	second, err := settings.Update(ctx, manager, def, func(v *payment) error { v.Enabled = false; return nil })
	if err != nil || second.Version != 2 {
		t.Fatalf("seed: %v", err)
	}
	client.Command("settings:history payments --scope=global").AssertSuccessful().AssertOutputContains("seed")
	client.Command("settings:restore payments 1 --scope=global --expected=2 --confirm").AssertSuccessful().AssertOutputContains("committed version 3")
	out, err := settings.Refresh(ctx, manager, def)
	if err != nil || !out.Value.Enabled || out.Version != 3 {
		t.Fatalf("restore: %v", err)
	}
}
