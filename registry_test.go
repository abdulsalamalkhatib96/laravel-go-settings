package settings_test

import (
	"reflect"
	"testing"

	"github.com/abdulsalamalkhatib96/laravel-go-settings"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
)

func TestGroupNamesAreSortedAndIndependent(t *testing.T) {
	type group struct {
		Enabled bool `settings:"enabled"`
	}
	m := settings.New(memory.New())
	for _, name := range []string{"zeta", "alpha"} {
		if err := settings.Register(m, settings.Define(name, group{})); err != nil {
			t.Fatal(err)
		}
	}
	names := m.GroupNames()
	if !reflect.DeepEqual(names, []string{"alpha", "zeta"}) {
		t.Fatalf("groups: %v", names)
	}
	names[0] = "changed"
	if !reflect.DeepEqual(m.GroupNames(), []string{"alpha", "zeta"}) {
		t.Fatal("registry mutated")
	}
}
