package home

import (
	"net/http"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/services"
)

// Root sends the visitor of a domain to its first page.
func Root(r *web.Request) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if tenant.DefaultSurface() != tenancy.SurfaceAgency {
		if !services.From(r.Context()).Portal.Exists() {
			return web.Abort(http.StatusNotFound)
		}

		return web.Redirect(portal.Path)
	}

	return web.Redirect("/app")
}

// Show renders the first page of the team.
func Show(r *web.Request) *web.Response {
	return page.Render(r, "Home", "core.nav.home")
}
