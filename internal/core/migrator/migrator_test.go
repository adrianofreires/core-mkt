package migrator

import (
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestSortModulesRespectsDAGOverInvertedTimestamps(t *testing.T) {
	nodes := []ModuleNode{
		{ID: "core"},
		{ID: "mod_b", Requires: []string{"core", "mod_a"}},
		{ID: "mod_a", Requires: []string{"core"}},
	}

	// mod_b has an EARLIER timestamp than mod_a, yet mod_a MUST run first.
	migrations := []sdk.Migration{
		{ModuleID: "mod_b", Version: "20260101_0001", Name: "create_b"},
		{ModuleID: "mod_a", Version: "20261231_0001", Name: "create_a"},
		{ModuleID: "core", Version: "20261231_0002", Name: "create_core"},
	}

	ordered, err := OrderMigrations(nodes, migrations)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantModules := []string{"core", "mod_a", "mod_b"}
	if len(ordered) != len(wantModules) {
		t.Fatalf("got %d migrations, want %d", len(ordered), len(wantModules))
	}
	for i, want := range wantModules {
		if ordered[i].ModuleID != want {
			t.Fatalf("ordered[%d].ModuleID = %q, want %q", i, ordered[i].ModuleID, want)
		}
	}
}

func TestSortModulesRejectsCycles(t *testing.T) {
	nodes := []ModuleNode{
		{ID: "mod_a", Requires: []string{"mod_b"}},
		{ID: "mod_b", Requires: []string{"mod_a"}},
	}
	if _, err := SortModules(nodes); err == nil {
		t.Fatal("expected cycle error, got nil")
	}
}
