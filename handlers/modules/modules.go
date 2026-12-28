// Package modules lets the owner choose which modules the agency uses.
package modules

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is the list of modules.
const Path = page.ModulesPath

type entry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version"`
	Enabled     bool   `json:"enabled"`
	// Settings is the page with its options for the person, or empty.
	Settings string `json:"settings"`
	// DisableHelp is what the module says that turning it off does, or empty for what is true of any of them.
	DisableHelp string `json:"disableHelp"`
}

// Index lists the modules that the agency may turn on or off.
func Index(r *web.Request) *web.Response {
	registry := services.From(r.Context()).Modules
	if !registry.Optional() {
		return web.Abort(http.StatusNotFound)
	}
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	states, err := registry.List(r, db.From(r).Pool(), principal)
	if err != nil {
		return web.Fail(err)
	}
	sections := page.Sections(registry, principal)
	entries := make([]entry, len(states))
	for i, state := range states {
		name, err := form.Text(r, state.Manifest.NameKey(), nil)
		if err != nil {
			return web.Fail(err)
		}
		description, err := form.Text(r, state.Manifest.DescriptionKey(), nil)
		if err != nil {
			return web.Fail(err)
		}
		entries[i] = entry{state.Manifest.ID, name, description, state.Manifest.Version, state.Enabled, "", ""}
		if at := slices.IndexFunc(sections, func(s page.Section) bool { return s.Module == state.Manifest.ID }); at >= 0 {
			entries[i].Settings = sections[at].Path
		}
		if help := state.Manifest.ID + ".module.disable_help"; registry.Texts().Has(help) {
			if entries[i].DisableHelp, err = form.Text(r, help, nil); err != nil {
				return web.Fail(err)
			}
		}
	}

	return page.Settings(r, "Modules", "core.settings.modules", inertia.Props{"modules": entries})
}

// Enable turns a module on.
func Enable(r *web.Request) *web.Response {
	registry := services.From(r.Context()).Modules

	return change(r, "core.modules.enabled", "core.modules.requires", func(p *auth.Principal, id string) error {
		return registry.Enable(r, db.From(r).Pool(), p, id, r.IP())
	})
}

// Disable turns a module off and keeps its data.
func Disable(r *web.Request) *web.Response {
	registry := services.From(r.Context()).Modules

	return change(r, "core.modules.disabled", "core.modules.required_by", func(p *auth.Principal, id string) error {
		return registry.Disable(r, db.From(r).Pool(), p, id, r.IP())
	})
}

func change(r *web.Request, done, blocked string, fn func(p *auth.Principal, id string) error) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("module")
	err = fn(principal, id)
	if dependency, ok := errors.AsType[*modules.DependencyError](err); ok {
		names := make([]string, len(dependency.Modules))
		for i, other := range dependency.Modules {
			if names[i], err = form.Text(r, other.NameKey(), nil); err != nil {
				return web.Fail(err)
			}
		}

		return form.Refuse(r, blocked, map[string]any{"names": strings.Join(names, ", ")})
	}
	switch {
	case errors.Is(err, auth.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, auth.ErrForbidden):
		return web.Abort(http.StatusForbidden)
	case err != nil:
		return web.Fail(err)
	}
	name, err := form.Text(r, id+".module.name", nil)
	if err != nil {
		return web.Fail(err)
	}

	// A module may say better what its own switch did: core.modules.enabled is <id>.module.enabled there.
	if own := id + ".module." + strings.TrimPrefix(done, "core.modules."); services.Texts(r.Context()).Has(own) {
		done = own
	}

	return form.Done(r, Path, done, map[string]any{"name": name})
}
