package settings

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/catalog"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

func catalogStore(r *web.Request) *catalog.Store { return catalog.NewStore(db.From(r).Pool()) }

// Services lists what the agency sells, with the price that each service usually has.
func Services(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	all, currency, err := catalogStore(r).List(r, principal)
	if err != nil {
		return web.Fail(err)
	}
	uses, err := services.From(r.Context()).Modules.ServicesUsed(r.Context(), db.From(r).Pool(), whoIn(r, principal))
	if err != nil {
		return web.Fail(err)
	}
	templates, err := services.From(r.Context()).Modules.ServiceTemplates(r.Context(), db.From(r).Pool(), whoIn(r, principal))
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsServices", "core.settings.services", inertia.Props{
		"services": append([]catalog.Item{}, all...), "currency": currency, "uses": uses, "max": catalog.MaxServices, "templates": templates,
	})
}

// StoreService adds a service, and UpdateService changes one. The store checks everything.
func StoreService(r *web.Request) *web.Response { return saveService(r, "", "core.services.created") }

// UpdateService is [StoreService] for one that exists.
func UpdateService(r *web.Request) *web.Response {
	if !sdk.IsID(r.PathValue("service")) {
		return web.Abort(http.StatusNotFound)
	}

	return saveService(r, r.PathValue("service"), "core.services.changed")
}

func saveService(r *web.Request, id, done string) *web.Response {
	var one sdk.Service
	if err := r.BindInto(&one); err != nil {
		return web.Fail(err)
	}
	one.ID = id

	return change(r, page.ServicesPath, done, nil, func(p *auth.Principal) error {
		return catalogStore(r).Save(r, p, one, r.IP())
	})
}

// RemoveService takes a service out of the catalog. The contracts that have it stay as they are.
func RemoveService(r *web.Request) *web.Response {
	return setRemoved(r, true, "core.services.removed")
}

// RestoreService brings a service back to the catalog.
func RestoreService(r *web.Request) *web.Response {
	return setRemoved(r, false, "core.services.restored")
}

func setRemoved(r *web.Request, removed bool, done string) *web.Response {
	if !sdk.IsID(r.PathValue("service")) {
		return web.Abort(http.StatusNotFound)
	}

	return change(r, page.ServicesPath, done, nil, func(p *auth.Principal) error {
		return catalogStore(r).SetRemoved(r, p, r.PathValue("service"), removed, r.IP())
	})
}

// ImportServices adds the lines that the browser read from a file, which never reaches the server.
func ImportServices(r *web.Request) *web.Response {
	var sent struct {
		Services []sdk.Service `json:"services"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	for i := range sent.Services {
		sent.Services[i].ID, sent.Services[i].Currency = "", "" // The one of the agency.
	}
	var added, had int
	if failed := try(r, func(p *auth.Principal) (err error) {
		added, had, err = catalogStore(r).Import(r, p, sent.Services, r.IP())

		return err
	}); failed != nil {
		return failed
	}

	return form.Done(r, page.ServicesPath, "core.services.imported", map[string]any{"count": added, "had": had})
}
