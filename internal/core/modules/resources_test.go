package modules_test

import (
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/modules/projects"
	"github.com/adrianofreires/core-mkt/sdk"
)

// screens is the real module of projects with the resources that a test chose.
type screens struct {
	sdk.Module
	resources []sdk.Resource
}

func (s screens) Resources() []sdk.Resource { return s.resources }

func TestTheApplicationDoesNotStartWithABrokenScreen(t *testing.T) {
	try := func(breakIt func(*sdk.Resource), more ...sdk.Resource) error {
		module := projects.New()
		resource := module.(sdk.ResourceProvider).Resources()[0]
		breakIt(&resource)
		_, err := modules.New([]modules.Entry{{
			ID: "projects", Version: module.Manifest().Version, Module: screens{module, append([]sdk.Resource{resource}, more...)},
		}})

		return err
	}
	unchanged := func(*sdk.Resource) {}
	if err := try(unchanged); err != nil {
		t.Fatal(err)
	}
	for name, breakIt := range map[string]func(*sdk.Resource){
		"a kind without texts":                    func(r *sdk.Resource) { r.Kind = "campaign" },
		"a page of the Core":                      func(r *sdk.Resource) { r.Path = "team" },
		"a page of another module":                func(r *sdk.Resource) { r.Path = "projectsx" },
		"an unknown icon":                         func(r *sdk.Resource) { r.Icon = "skull" },
		"a permission of someone else":            func(r *sdk.Resource) { r.Write = "core.roles.manage" },
		"no list":                                 func(r *sdk.Resource) { r.List = nil },
		"statuses that nobody changes":            func(r *sdk.Resource) { r.SetStatus = nil },
		"statuses that nobody saves":              func(r *sdk.Resource) { r.StatusEditor = &sdk.StatusEditor{Permission: r.Write} },
		"exports that never come":                 func(r *sdk.Resource) { r.Export = nil },
		"a place of the menu that does not exist": func(r *sdk.Resource) { r.Under = "campaign" },
		"a place of the menu under itself":        func(r *sdk.Resource) { r.Under = r.Kind },
		"an action that does nothing":             func(r *sdk.Resource) { r.Actions = []sdk.Action{{Name: "archive"}} },
	} {
		if try(breakIt) == nil {
			t.Errorf("%s: got no error", name)
		}
	}
	if try(unchanged, projects.New().(sdk.ResourceProvider).Resources()[0]) == nil {
		t.Error("the same screen twice: got no error")
	}
}
