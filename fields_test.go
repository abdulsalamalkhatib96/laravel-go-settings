package settings_test

import (
	"context"
	"errors"
	s "github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
	"testing"
)

func TestFieldInheritance(t *testing.T) {
	type region struct {
		Country string `settings:"country"`
		Active  bool   `settings:"active"`
	}
	ctx := context.Background()
	d := s.Define("region", region{"US", true})
	m := s.New(memory.New())
	if e := s.Register(m, d); e != nil {
		t.Fatal(e)
	}
	tenant := scope.Tenant("a")
	if _, e := s.Update(ctx, m, d, func(r *region) error { r.Country = "AE"; return nil }); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Update(ctx, m, d, func(r *region) error { r.Active = false; return nil }, s.WithScope(tenant)); e != nil {
		t.Fatal(e)
	}
	primary := s.FieldLayer{Scope: tenant, Fields: []string{"active"}}
	fallback := s.FieldLayer{Scope: scope.Global(), Fields: []string{"active", "country"}}
	v, src, e := s.ResolveFields(ctx, m, d, primary, fallback)
	if e != nil || v.Value.Country != "AE" || v.Value.Active || src["active"] == src["country"] {
		t.Fatal(e, src)
	}
	if _, e := s.Save(ctx, m, d, v); !errors.Is(e, s.ErrInvalidSnapshot) {
		t.Fatal("merged view was writable")
	}
	if _, _, e := s.ResolveFields(ctx, m, d, primary, primary); !errors.Is(e, s.ErrUnknownScope) {
		t.Fatal(e)
	}
	if _, _, e := s.ResolveFields(ctx, m, d, s.FieldLayer{Scope: tenant, Fields: []string{"unknown"}}); !errors.Is(e, s.ErrInvalidValue) {
		t.Fatal(e)
	}
	sm, sd, _ := setup(t)
	if _, _, e := s.ResolveFields(ctx, sm, sd, s.FieldLayer{Scope: tenant, Fields: []string{"count"}}); !errors.Is(e, s.ErrInvalidValue) {
		t.Fatal(e)
	}
}
