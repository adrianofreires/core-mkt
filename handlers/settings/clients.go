package settings

import (
	"cmp"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has the settings about clients: their groups, and what a new one needs.

// ClientGroups lists the groups of clients.
func ClientGroups(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	groups, err := clientStore(r).Groups(r, principal)
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsClientGroups", "core.settings.client_groups", inertia.Props{
		"groups": append([]clients.Group{}, groups...), "maxNameLength": clients.LongestGroup,
	})
}

// StoreClientGroup creates a group.
func StoreClientGroup(r *web.Request) *web.Response {
	return saveGroup(r, "core.groups.created", func(p *auth.Principal, name string) error {
		return clientStore(r).CreateGroup(r, p, name, r.IP())
	})
}

// UpdateClientGroup renames a group.
func UpdateClientGroup(r *web.Request) *web.Response {
	return saveGroup(r, "core.groups.changed", func(p *auth.Principal, name string) error {
		return clientStore(r).RenameGroup(r, p, r.PathValue("group"), name, r.IP())
	})
}

func saveGroup(r *web.Request, done string, fn func(p *auth.Principal, name string) error) *web.Response {
	var fields struct {
		Name string `json:"name"`
	}
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}

	return change(r, page.ClientGroupsPath, done, nil, func(p *auth.Principal) error { return fn(p, fields.Name) })
}

// DestroyClientGroup takes a group away. Its clients stay.
func DestroyClientGroup(r *web.Request) *web.Response {
	return change(r, page.ClientGroupsPath, "core.groups.deleted", nil, func(p *auth.Principal) error {
		return clientStore(r).DeleteGroup(r, p, r.PathValue("group"), r.IP())
	})
}

// Clients has what a new client starts with and needs.
func Clients(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	rules, groups, err := clientStore(r).FormChoices(r, principal)
	if err != nil {
		return web.Fail(err)
	}
	lacking, err := clientStore(r).Lacking(r, principal)
	if err != nil {
		return web.Fail(err)
	}
	agency, err := store(r).Agency(r, principal)
	if err != nil {
		return web.Fail(err)
	}
	rules.Kind, rules.Country = cmp.Or(rules.Kind, string(clients.Organization)), cmp.Or(rules.Country, services.From(r.Context()).Modules.Home(principal, agency.Country))

	return page.Settings(r, "SettingsClients", "core.settings.clients", inertia.Props{
		"rules": rules, "countries": clients.Countries, "lacking": lacking, "grouped": len(groups) > 0,
	})
}

// SaveClients changes it.
func SaveClients(r *web.Request) *web.Response {
	var fields clients.Rules
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}

	return change(r, page.ClientsPath, "core.client_rules.saved", nil, func(p *auth.Principal) error {
		agency, err := store(r).Agency(r, p)
		if err != nil {
			return err
		}
		if fields.Country == services.From(r.Context()).Modules.Home(p, agency.Country) {
			fields.Country = "" // It follows that of the agency.
		}

		return clientStore(r).SaveRules(r, p, fields, r.IP())
	})
}

func clientStore(r *web.Request) *clients.Store { return clients.NewStore(db.From(r).Pool()) }
