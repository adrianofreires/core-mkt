package modules_test

import (
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests/fixture"
)

func register(added ...*fixture.Module) (*modules.Registry, error) {
	entries := make([]modules.Entry, len(added))
	for i, m := range added {
		entries[i] = modules.Entry{ID: "notes", Version: "0.1.0", Module: m, Fixed: m.Fixed}
		if m.Declared.ID == "reminders" {
			entries[i].ID = "reminders"
		}
	}

	return modules.New(entries)
}

func TestTheTextsOfModulesJoinThoseOfTheCore(t *testing.T) {
	registry, err := register(fixture.Notes(), fixture.Reminders())
	if err != nil {
		t.Fatal(err)
	}
	texts := registry.Texts()
	file, _ := texts.File("pt-BR")
	// Reminders has no Portuguese.
	for _, want := range []string{`"notes.module.name":"Anotações"`, `"reminders.module.name":"Reminders"`, `"core.nav.modules":"Módulos"`} {
		if !strings.Contains(string(file), want) {
			t.Errorf("the Portuguese catalog lacks %s", want)
		}
	}
	if texts.Version() == i18n.Core().Version() {
		t.Error("browsers would keep the catalog without the modules")
	}
}

func TestTheApplicationDoesNotStartWithABrokenModule(t *testing.T) {
	for name, breakIt := range map[string]func(*fixture.Module){
		"another version than modules.yaml": func(m *fixture.Module) { m.Declared.Version = "0.2.0" },
		"another id than modules.yaml":      func(m *fixture.Module) { m.Declared.ID = "other" },
		"the id of the Core":                func(m *fixture.Module) { m.Declared.ID = "core" },
		"a newer SDK":                       func(m *fixture.Module) { m.Declared.CoreSDKVersion = "0.11.0" },
		"a requirement that is not there":   func(m *fixture.Module) { m.Declared.Requires = []string{"missing"} },
		"a permission of the Core":          func(m *fixture.Module) { m.Declared.Permissions.Agency = []string{"core.roles.manage"} },
		"a repeated permission":             func(m *fixture.Module) { m.Declared.Permissions.Agency = []string{"notes.read", "notes.read"} },
		"a permission without a text":       func(m *fixture.Module) { m.Declared.Permissions.Agency = []string{"notes.delete"} },
		"a migration of another module":     func(m *fixture.Module) { m.SQL[0].ModuleID = "core" },
		"two migrations with one version":   func(m *fixture.Module) { m.SQL = append(m.SQL, m.SQL[0]) },
		"no texts":                          func(m *fixture.Module) { m.Texts = nil },
		"a text of the Core": func(m *fixture.Module) {
			m.Texts = map[string]string{"en": strings.Replace(m.Texts["en"], "{", `{"core.nav.home": "Mine",`, 1)}
		},
	} {
		notes := fixture.Notes()
		breakIt(notes)
		if _, err := register(notes); err == nil {
			t.Errorf("%s: got no error", name)
		}
	}
	if _, err := register(fixture.Notes(), fixture.Notes()); err == nil {
		t.Error("the same module twice: got no error")
	}
	if _, err := register(fixture.Reminders()); err == nil {
		t.Error("a module without the one it requires: got no error")
	}
}

func TestSupportsComparesSDKVersions(t *testing.T) {
	for version, want := range map[string]bool{
		sdk.Version: true, "0.5.0": false, "0.6.0": false, "0.7.0": false, "0.3.0": false, "0.1.0": false, "1.0.0": false, "": false, "0.1": false, "x.1.0": false,
	} {
		if got := sdk.Supports(version) == nil; got != want {
			t.Errorf("%q: got %v, want %v", version, got, want)
		}
	}
}

func TestAFixedModuleRequiresOnlyFixedOnes(t *testing.T) {
	notes, reminders := fixture.Notes(), fixture.Reminders()
	reminders.Fixed = true
	if _, err := register(notes, reminders); err == nil {
		t.Error("a fixed module may lose what it requires")
	}
	notes.Fixed = true
	registry, err := register(notes, reminders)
	if err != nil {
		t.Fatal(err)
	}
	if registry.Optional() {
		t.Error("there is nothing to turn on or off")
	}
}
