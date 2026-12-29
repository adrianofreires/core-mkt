package home

import (
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/announcements"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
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
	mine, err := announcements.Mine(r)
	if err != nil {
		return web.Fail(err)
	}
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return page.Render(r, "Home", "core.nav.home", inertia.Props{"announcements": mine, "announces": p.CanManageAnnouncements()})
}
