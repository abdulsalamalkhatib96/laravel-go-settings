package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
)

func TestExplicitScopeResolution(t *testing.T) {
	ctx := context.Background()
	m, d, _ := setup(t)
	brand := scope.Brand("brand-a")
	tenant := scope.Tenant("tenant-a")
	chain := []scope.Scope{tenant, brand, scope.Global()}
	resolved, err := settings.Resolve(ctx, m, d, chain...)
	if err != nil || resolved.Persisted || resolved.Source != "" || resolved.Snapshot.Value.Names[0] != "default" {
		t.Fatalf("defaults: %v", err)
	}
	if _, err := settings.Update(ctx, m, d, func(c *config) error { c.Count = 10; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Update(ctx, m, d, func(c *config) error { c.Count = 20; return nil }, settings.WithScope(brand)); err != nil {
		t.Fatal(err)
	}
	resolved, err = settings.Resolve(ctx, m, d, chain...)
	source, _ := brand.Key()
	if err != nil || !resolved.Persisted || resolved.Source != source || resolved.Snapshot.Value.Count != 20 {
		t.Fatalf("brand fallback: %v", err)
	}
	if _, err := settings.Save(ctx, m, d, resolved.Snapshot, settings.WithScope(brand)); !errors.Is(err, settings.ErrInvalidSnapshot) {
		t.Fatalf("inherited snapshot writable: %v", err)
	}
	resolved, err = settings.Resolve(ctx, m, d, tenant)
	if err != nil || resolved.Persisted || resolved.Snapshot.Value.Count != 0 {
		t.Fatalf("implicit fallback: %v", err)
	}
	if _, err := settings.Update(ctx, m, d, func(c *config) error { c.Count = 0; return nil }, settings.WithScope(tenant)); err != nil {
		t.Fatal(err)
	}
	resolved, err = settings.Resolve(ctx, m, d, chain...)
	source, _ = tenant.Key()
	if err != nil || resolved.Source != source || resolved.Snapshot.Value.Count != 0 {
		t.Fatalf("explicit zero override: %v", err)
	}
	for _, invalid := range [][]scope.Scope{nil, {tenant, tenant}, {tenant, scope.Brand("")}} {
		if _, err := settings.Resolve(ctx, m, d, invalid...); !errors.Is(err, settings.ErrUnknownScope) {
			t.Fatalf("invalid chain accepted: %v", err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := settings.Resolve(canceled, m, d, chain...); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestNonSecretImport(t *testing.T) {
	ctx := context.Background()
	m, d, _ := setup(t)
	brand := settings.WithScope(scope.Brand("brand-a"))
	if _, err := settings.Update(ctx, m, d, func(c *config) error { c.Secret = "keep"; return nil }, brand); err != nil {
		t.Fatal(err)
	}
	out, err := settings.Import(ctx, m, d, map[string]json.RawMessage{"count": json.RawMessage("7")}, brand)
	if err != nil || out.Value.Count != 7 || out.Value.Secret != "keep" || out.Value.Names[0] != "default" {
		t.Fatalf("patch: %v", err)
	}
	for _, field := range []string{"secret", "unknown"} {
		if _, err := settings.Import(ctx, m, d, map[string]json.RawMessage{field: json.RawMessage("\"bad\"")}, brand); !errors.Is(err, settings.ErrInvalidValue) {
			t.Fatalf("invalid field accepted: %v", err)
		}
	}
	if err := settings.Lock(ctx, m, d, "count", brand); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Import(ctx, m, d, map[string]json.RawMessage{"count": json.RawMessage("8")}, brand); !errors.Is(err, settings.ErrLockedSetting) {
		t.Fatalf("lock bypass: %v", err)
	}
	current, err := settings.Refresh(ctx, m, d, brand)
	if err != nil || current.Value.Count != 7 || current.Value.Secret != "keep" {
		t.Fatalf("failed imports changed settings: %v", err)
	}
}
