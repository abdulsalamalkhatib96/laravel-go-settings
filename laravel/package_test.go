package laravel

import (
	"context"
	"errors"
	"testing"

	settings "github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
	framework "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
)

func TestNativeRegistrationAndCommands(t *testing.T) {
	type payment struct {
		Enabled bool `settings:"enabled"`
	}
	definition := settings.Define("payments", payment{Enabled: true})
	manager := settings.New(memory.New())
	if err := settings.Register(manager, definition); err != nil {
		t.Fatal(err)
	}
	pkg, err := New(manager, Options{EnableCommands: true})
	if err != nil {
		t.Fatal(err)
	}
	client := laraveltest.New(t, framework.Options{
		Packages: []framework.Package{pkg},
		Drivers:  []db.Driver{sqlite.Driver},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}))
	ctx := client.Context()
	if From(ctx) != manager {
		t.Fatal("wrong application manager")
	}
	client.Command("settings:list").AssertSuccessful().AssertOutputContains("payments")
	updated, err := settings.Update(ctx, From(ctx), definition, func(v *payment) error {
		v.Enabled = false
		return nil
	}, settings.WithScope(scope.Brand("a")))
	if err != nil || updated.Value.Enabled {
		t.Fatalf("update: %v", err)
	}
	global, err := settings.Load(context.Background(), manager, definition)
	if err != nil || !global.Value.Enabled {
		t.Fatalf("global settings changed: %v", err)
	}
}

func TestNilManagerRejected(t *testing.T) {
	if _, err := New(nil, Options{}); !errors.Is(err, settings.ErrRepositoryUnavailable) {
		t.Fatal(err)
	}
}
