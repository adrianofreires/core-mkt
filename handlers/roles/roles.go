// Package roles lets the agency decide what each role of its team can do.
package roles

import (
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is the list of roles. Each role has a page below it.
const Path = "/app/roles"

const maxNameLength = 60

type entry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Members  int    `json:"members"`
	Editable bool   `json:"editable"`
}

type details struct {
	entry
	DataScope   string   `json:"dataScope"`
	Permissions []string `json:"permissions"`
}

type permission struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Dangerous bool   `json:"dangerous"`
	// Held reports that the person who is looking has it, and so may give it.
	Held bool `json:"held"`
}

// Index lists the roles.
func Index(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	roles, err := store(r).Roles(r, principal)
	if err != nil {
		return web.Fail(err)
	}
	entries := make([]entry, len(roles))
	for i := range roles {
		if entries[i], err = present(r, &roles[i]); err != nil {
			return web.Fail(err)
		}
	}

	return page.Render(r, "Roles", "core.nav.roles", inertia.Props{"roles": entries})
}

// Create has the form for a new role.
func Create(r *web.Request) *web.Response { return edit(r, nil) }

// Show has the form of a role, which is read-only for whoever may not change it.
func Show(r *web.Request) *web.Response {
	role, refusal := find(r)
	if refusal != nil {
		return refusal
	}
	shown, err := present(r, role)
	if err != nil {
		return web.Fail(err)
	}

	return edit(r, &details{shown, string(role.DataScope), append([]string{}, role.Permissions...)})
}

func edit(r *web.Request, role *details) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	all, err := store(r).Permissions(r, principal)
	if err != nil {
		return web.Fail(err)
	}
	permissions := make([]permission, 0, len(all))
	for _, p := range all {
		// A module that left the installation took its texts along.
		if !services.Texts(r.Context()).Has(p.DescriptionKey) {
			continue
		}
		label, err := form.Text(r, p.DescriptionKey, nil)
		if err != nil {
			return web.Fail(err)
		}
		permissions = append(permissions, permission{p.Key, label, p.Dangerous, principal.HasPermission(p.Key)})
	}

	return page.Render(r, "Role", "core.nav.roles", inertia.Props{
		"role": role, "permissions": permissions, "dataScopes": auth.DataScopes, "maxNameLength": maxNameLength,
	})
}

// Store creates a role.
func Store(r *web.Request) *web.Response {
	params, err := input(r)
	if err != nil {
		return web.Fail(err)
	}

	return answer(r, "core.roles.saved", func(p *auth.Principal) error {
		return store(r).CreateRole(r, p, params, r.IP())
	})
}

// Update changes a role.
func Update(r *web.Request) *web.Response {
	params, err := input(r)
	if err != nil {
		return web.Fail(err)
	}
	role, refusal := find(r)
	if refusal != nil {
		return refusal
	}
	// A role that comes with the system keeps its translated name until someone chooses another.
	if role.CustomName == "" {
		name, err := form.RoleName(r, role.Role)
		if err != nil {
			return web.Fail(err)
		}
		if params.Name == name {
			params.Name = ""
		}
	}

	return answer(r, "core.roles.saved", func(p *auth.Principal) error {
		return store(r).UpdateRole(r, p, role.ID, params, r.IP())
	})
}

// Destroy deletes a role that nobody has.
func Destroy(r *web.Request) *web.Response {
	return answer(r, "core.roles.deleted", func(p *auth.Principal) error {
		return store(r).DeleteRole(r, p, r.PathValue("role"), r.IP())
	})
}

func input(r *web.Request) (auth.RoleParams, error) {
	var fields struct {
		Name        string   `json:"name"`
		DataScope   string   `json:"dataScope"`
		Permissions []string `json:"permissions"`
	}
	err := r.ValidateInto(&fields,
		rule.Field(&fields.Name, rule.Required, rule.Max(maxNameLength)),
		rule.Field(&fields.DataScope, rule.Required, form.DataScope),
	)

	return auth.RoleParams{Name: fields.Name, DataScope: auth.DataScope(fields.DataScope), Permissions: fields.Permissions}, err
}

// find returns the role of the route, or the refusal.
func find(r *web.Request) (*auth.RoleDetails, *web.Response) {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return nil, web.Fail(err)
	}
	role, err := store(r).RoleByID(r, principal, r.PathValue("role"))
	if errors.Is(err, auth.ErrNotFound) {
		return nil, web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return nil, web.Fail(err)
	}

	return role, nil
}

func answer(r *web.Request, done string, fn func(*auth.Principal) error) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	err = fn(principal)
	switch {
	case errors.Is(err, auth.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, auth.ErrForbidden):
		return form.Refuse(r, "core.roles.out_of_reach", nil)
	case errors.Is(err, auth.ErrRoleInUse):
		return form.Refuse(r, "core.roles.in_use", nil)
	case errors.Is(err, auth.ErrRoleNameTaken):
		return form.RefuseField(r, "name", "core.roles.name_taken", nil)
	case err != nil:
		return web.Fail(err)
	}

	return form.Done(r, Path, done, nil)
}

func present(r *web.Request, role *auth.RoleDetails) (entry, error) {
	name, err := form.RoleName(r, role.Role)

	return entry{role.ID, name, role.Members, role.Editable}, err
}

func store(r *web.Request) *auth.SessionStore { return auth.NewSessionStore(db.From(r).Pool()) }
